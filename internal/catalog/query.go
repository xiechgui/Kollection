package catalog

import (
    "database/sql"
    "encoding/json"
    "fmt"
    "slices"
    "strconv"
    "strings"
)

type Sort struct {
    Field string `json:"field,omitempty"`
    Property string `json:"property,omitempty"`
    Direction string `json:"direction"`
}
type Selection struct {
    Fields []string `json:"fields"`
    Properties []string `json:"properties"`
}
type Expansion struct {
    Property string `json:"property"`
    Fields []string `json:"fields"`
    Extras bool `json:"extras"`
}
type Query struct {
    Stream bool `json:"stream,omitempty"`
    Live bool `json:"live,omitempty"`
    Where *Filter `json:"where,omitempty"`
    Select *Selection `json:"select,omitempty"`
    Expand []Expansion `json:"expand,omitempty"`
    OrderBy []Sort `json:"orderBy,omitempty"`
    Limit int `json:"limit,omitempty"`
    Cursor string `json:"cursor,omitempty"`
}
type Page struct {
    Revision int64 `json:"revision"`
    Items []map[string]any `json:"items"`
    Next string `json:"nextCursor,omitempty"`
    Total int `json:"total"`
}
type Schema struct {
    *State
    Total int `json:"total"`
    Counts map[string]int `json:"counts"`
}
// Definitions returns only the schema, without scanning item or value counts.
func Definitions(db *sql.DB)(*State,error){
    tx,err:=db.Begin()
    if err!=nil{return nil,err}
    defer tx.Rollback()
    return schemaState(tx)
}

func Describe(db *sql.DB)(*Schema,error){
    tx,e:=db.Begin()
    if e!=nil{return nil,e}
    defer tx.Rollback()
    s,e:=schemaState(tx)
    if e!=nil{return nil,e}
    out:=&Schema{State:s,Counts:map[string]int{}}
    if e=tx.QueryRow("SELECT count(*) FROM items").Scan(&out.Total);e!=nil{return nil,e}
    e=each(tx,`WITH RECURSIVE effective(item,tag) AS (
        SELECT item,tag FROM item_tags UNION SELECT e.item,t.parent FROM effective e
        JOIN tags t ON t.id=e.tag WHERE t.parent IS NOT NULL)
        SELECT tag,count(*) FROM effective GROUP BY tag UNION ALL
        SELECT property,count(DISTINCT item) FROM entries GROUP BY property`,func(r *sql.Rows)error{
        var key string
        var n int
        if e:=r.Scan(&key,&n);e!=nil{return e}
        out.Counts[key]=n
        return nil
    })
    return out,e
}

func order(b *builder,sorts []Sort)(string,error){
    if len(sorts)>4{return "",Invalid}
    if len(sorts)==0{return "i.updated_at DESC,i.id",nil}
    var clauses []string
    for _,sort:=range sorts{
        if sort.Direction!="desc"&&sort.Direction!="asc"{return "",Invalid}
        term:=map[string]string{"name":"i.name COLLATE NOCASE","updatedAt":"i.updated_at","createdAt":"i.created_at","id":"i.id"}[sort.Field]
        if sort.Property!=""{
            p,ok:=b.defs[sort.Property]
            if !ok||sort.Field!=""||p.Kind=="reference"||p.Mode!="single"{return "",Invalid}
            term="(SELECT "+cast("scalar",p)+" FROM entries WHERE item=i.id AND property="+b.bind(p.ID)+" AND position=0)"
        }
        if term==""{return "",Invalid}
        clauses=append(clauses,term+" "+sort.Direction+" NULLS LAST")
    }
    return strings.Join(clauses,",")+",i.id",nil
}

var fields=[]string{"id","name","tags","createdAt","updatedAt","revision"}
func project(i *Item,names []string)map[string]any{
    all:=map[string]any{"id":i.ID,"name":i.Name,"tags":i.Tags,"createdAt":i.CreatedAt,"updatedAt":i.UpdatedAt,"revision":i.Revision}
    out:=map[string]any{}
    for _,k:=range names{out[k]=all[k]}
    return out
}
func QueryItems(db *sql.DB,q Query)(*Page,error){
    if q.Limit==0{q.Limit=50}
    if q.Limit<1||q.Limit>200||len(q.Expand)>12{return nil,Invalid}
    tx,e:=db.Begin()
    if e!=nil{return nil,e}
    defer tx.Rollback()
    s,e:=schemaState(tx)
    if e!=nil{return nil,e}
    b:=&builder{schema:s,defs:map[string]Property{}}
    for _,p:=range s.Properties{b.defs[p.ID]=p}
    names:=fields
    if q.Select!=nil{
        names=q.Select.Fields
        for _,k:=range names{if !slices.Contains(fields,k){return nil,Invalid}}
        for _,k:=range q.Select.Properties{if _,ok:=b.defs[k];!ok{return nil,Invalid}}
    }
    for _,x:=range q.Expand{
        if b.defs[x.Property].Kind!="reference"{return nil,Invalid}
        for _,k:=range x.Fields{if !slices.Contains(fields,k){return nil,Invalid}}
    }
    offset:=0
    after:=""
    if q.Live&&!q.Stream{return nil,Invalid}
    if q.Stream{
        if len(q.OrderBy)>0{return nil,Invalid}
        if q.Cursor!=""{
            a,id,ok:=strings.Cut(q.Cursor,":")
            v,err:=strconv.ParseInt(a,10,64)
            if !ok||err!=nil||len(id)==0||len(id)>128{return nil,Invalid}
            if !q.Live&&v!=s.Revision{return nil,Conflict}
            after=id
        }
    }else if q.Cursor!=""{
        a,c,ok:=strings.Cut(q.Cursor,".")
        v,err:=strconv.ParseInt(a,10,64)
        if err!=nil||!ok{return nil,Invalid}
        offset,err=strconv.Atoi(c)
        if err!=nil||offset<0{return nil,Invalid}
        if v!=s.Revision{return nil,Conflict}
    }
    where:="1"
    if q.Where!=nil{
        where,e=b.compile(*q.Where,0)
        if e!=nil{return nil,e}
    }
    out:=&Page{Revision:s.Revision,Items:[]map[string]any{}}
    base:=" FROM items i WHERE "+where
    limit:=q.Limit
    if q.Stream{
        base+=" AND i.id>"+b.bind(after)
        out.Total=-1
        limit++
    }else if e=tx.QueryRow("SELECT count(*)"+base,b.args...).Scan(&out.Total);e!=nil{return nil,e}
    sorting,e:=order(b,q.OrderBy)
    if e!=nil{return nil,e}
    if q.Stream{sorting="i.id"}
    var ids []string
    e=each(tx,"SELECT i.id"+base+" ORDER BY "+sorting+" LIMIT ? OFFSET ?",func(r *sql.Rows)error{
        var id string
        if err:=r.Scan(&id);err!=nil{return err}
        ids=append(ids,id)
        return nil
    },append(b.args,limit,offset)...)
    if e!=nil{return nil,e}
    if offset+len(ids)<out.Total{out.Next=fmt.Sprintf("%d.%d",s.Revision,offset+len(ids))}
    if q.Stream&&len(ids)>q.Limit{
        ids=ids[:q.Limit]
        out.Next=fmt.Sprintf("%d:%s",s.Revision,ids[len(ids)-1])
    }
    var props []string
    if q.Select!=nil{
        props=append([]string{},q.Select.Properties...)
        for _,x:=range q.Expand{props=append(props,x.Property)}
    }
    items,e:=loadSelected(tx,ids,props,slices.Contains(names,"tags"))
    if e!=nil{return nil,e}
    targets:=map[string]*Item{}
    var linked []string
    for _,i:=range items{
        for _,x:=range q.Expand{
            for _,v:=range i.Values[x.Property]{
                if _,ok:=targets[v.Target];!ok{linked=append(linked,v.Target);targets[v.Target]=nil}
            }
        }
    }
    if len(linked)>2000{return nil,Invalid}
    linkedTags:=false
    for _,x:=range q.Expand{linkedTags=linkedTags||slices.Contains(x.Fields,"tags")}
    details,e:=loadSelected(tx,linked,[]string{},linkedTags)
    if e!=nil{return nil,e}
    for _,i:=range details{targets[i.ID]=i}
    for _,i:=range items{
        record:=project(i,names)
        if q.Select==nil{record["values"]=i.Values
        }else if len(q.Select.Properties)>0{
            props:=map[string][]Value{}
            for _,key:=range q.Select.Properties{
                if v,ok:=i.Values[key];ok{props[key]=v}
            }
            record["values"]=props
        }
        if len(q.Expand)>0{
            expanded:=map[string][]map[string]any{}
            for _,x:=range q.Expand{
                for _,v:=range i.Values[x.Property]{
                    names:=x.Fields
                    if len(names)==0{names=[]string{"id","name"}}
                    ref:=project(targets[v.Target],names)
                    if x.Extras{ref["extras"]=v.Extras}
                    expanded[x.Property]=append(expanded[x.Property],ref)
                }
            }
            record["expanded"]=expanded
        }
        out.Items=append(out.Items,record)
    }
    return out,nil
}

type Link struct{
    ID string `json:"id"`
    Name string `json:"name"`
    Property string `json:"property"`
    Extras []string `json:"extras"`
}
type Detail struct{
    *Item
    Incoming []Link `json:"incoming"`
    Targets map[string]string `json:"targets"`
}
func Get(db *sql.DB,id string)(*Detail,error){
    tx,e:=db.Begin()
    if e!=nil{return nil,e}
    defer tx.Rollback()
    items,e:=load(tx,[]string{id})
    if e!=nil{return nil,e}
    d:=&Detail{Item:items[0],Incoming:[]Link{},Targets:map[string]string{}}
    e=each(tx,`SELECT i.id,i.name,e.property,e.extras FROM entries e JOIN items i ON i.id=e.item
        WHERE e.target=? ORDER BY i.name,e.property,e.position`,func(r *sql.Rows)error{
        var x Link
        var raw []byte
        if e:=r.Scan(&x.ID,&x.Name,&x.Property,&raw);e!=nil{return e}
        if e:=json.Unmarshal(raw,&x.Extras);e!=nil{return e}
        d.Incoming=append(d.Incoming,x)
        return nil
    },id)
    if e!=nil{return nil,e}
    e=each(tx,"SELECT DISTINCT i.id,i.name FROM entries e JOIN items i ON i.id=e.target WHERE e.item=?",func(r *sql.Rows)error{
        var key,name string
        if e:=r.Scan(&key,&name);e!=nil{return e}
        d.Targets[key]=name
        return nil
    },id)
    return d,e
}
