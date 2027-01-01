// Package catalog owns the domain model. All IDs are scoped to a single database.
package catalog

import (
    "crypto/rand"
    "database/sql"
    _ "embed"
    "encoding/hex"
    "encoding/json"
    "errors"
    "strings"
    "unicode/utf8"
)

//go:embed schema.sql
var DDL string

type Tag struct {
    ID string `json:"id"`
    Name string `json:"name"`
    Parent string `json:"parent"`
}
type Property struct {
    ReadOnly bool `json:"readOnly"`
    Cover bool `json:"cover"`
    ID string `json:"id"`
    Owner string `json:"owner"`
    Name string `json:"name"`
    Kind string `json:"kind"`
    Mode string `json:"mode"`
    Options []string `json:"options"`
    Target string `json:"target"`
    Reverse string `json:"reverse"`
    Extras []string `json:"extras"`
}
type Value struct {
    Text string `json:"text"`
    Target string `json:"target"`
    Extras []string `json:"extras"`
}
type Item struct {
    ID string `json:"id"`
    Name string `json:"name"`
    Tags []string `json:"tags"`
    Values map[string][]Value `json:"values"`
    CreatedAt string `json:"createdAt"`
    UpdatedAt string `json:"updatedAt"`
    Revision int64 `json:"revision"`
}
type State struct {
    Revision int64 `json:"revision"`
    Tags []Tag `json:"tags"`
    Properties []Property `json:"properties"`
    Items []*Item `json:"items,omitempty"`
}


type Problem string
func (p Problem) Error() string { return string(p) }
const (
    Missing Problem = "对象不存在"
    Invalid Problem = "名称、类型或属性值有误"
    Conflict Problem = "收藏库已发生变化，请刷新后重新编辑"
    InUse Problem = "仍有子标签、引用或目标限制，请先解除关联"
    Duplicate Problem = "同一范围内的名称或集合值不能重复"
)

func uid() string {
    var data [16]byte
    rand.Read(data[:])
    return hex.EncodeToString(data[:])
}
func valid(s string) bool {
    return strings.TrimSpace(s)!="" && !strings.ContainsAny(s,"\x00\r\n") && utf8.RuneCountInString(s)<=256
}
func encoded(x any) string {
    b,err:=json.Marshal(x)
    if err!=nil {panic(err)} // Only slices of strings are persisted as JSON.
    return string(b)
}
func optional(id string) any {
    if id=="" {return nil}
    return id
}

func each(tx *sql.Tx, query string, visit func(*sql.Rows) error,args ...any) error {
    rows,err:=tx.Query(query,args...)
    if err!=nil {return err}
    defer rows.Close()
    for rows.Next(){
        if err=visit(rows);err!=nil {return err}
    }
    return rows.Err()
}

func schemaState(tx *sql.Tx) (*State,error) {
    s:=&State{Tags:[]Tag{},Properties:[]Property{},Items:[]*Item{}}
    if err:=tx.QueryRow("SELECT revision FROM catalog").Scan(&s.Revision);err!=nil{return nil,err}
    err:=each(tx,"SELECT id,name,IFNULL(parent,'') FROM tags ORDER BY rowid",func(r *sql.Rows)error{
        var t Tag
        if e:=r.Scan(&t.ID,&t.Name,&t.Parent);e!=nil{return e}
        s.Tags=append(s.Tags,t)
        return nil
    })
    if err!=nil{return nil,err}
    err=each(tx,`SELECT id,owner,name,kind,mode,options,IFNULL(target,''),reverse_name,extras,IFNULL(read_only,0),IFNULL(cover,0)
        FROM properties p LEFT JOIN field_options f ON f.property=p.id ORDER BY p.rowid`,func(r *sql.Rows)error{
        var p Property
        var options,extras []byte
        if e:=r.Scan(&p.ID,&p.Owner,&p.Name,&p.Kind,&p.Mode,&options,&p.Target,&p.Reverse,&extras,&p.ReadOnly,&p.Cover);e!=nil{return e}
        if json.Unmarshal(options,&p.Options)!=nil||json.Unmarshal(extras,&p.Extras)!=nil{return Invalid}
        s.Properties=append(s.Properties,p)
        return nil
    })
    if err!=nil{return nil,err}
    return s,nil
}

// Load only the requested rows and their directly assigned data.
func load(tx *sql.Tx,ids []string)([]*Item,error){
    return loadSelected(tx,ids,nil,true)
}
func loadSelected(tx *sql.Tx,ids,props []string,tags bool)([]*Item,error){
    if len(ids)==0{return []*Item{},nil}
    index:=map[string]*Item{}
    selection:=" IN (SELECT value FROM json_each(?))"
    arg:=encoded(ids)
    err:=each(tx,"SELECT id,name,created_at,updated_at,revision FROM items WHERE id"+selection,func(r *sql.Rows)error{
        i:=&Item{Tags:[]string{},Values:map[string][]Value{}}
        if e:=r.Scan(&i.ID,&i.Name,&i.CreatedAt,&i.UpdatedAt,&i.Revision);e!=nil{return e}
        index[i.ID]=i
        return nil
    },arg)
    if err!=nil{return nil,err}
    if tags{
    err=each(tx,"SELECT item,tag FROM item_tags WHERE item"+selection+" ORDER BY rowid",func(r *sql.Rows)error{
        var id,tag string
        if e:=r.Scan(&id,&tag);e!=nil{return e}
        i:=index[id]
        if i==nil{return errors.New("orphan membership")}
        i.Tags=append(i.Tags,tag)
        return nil
    },arg)
    if err!=nil{return nil,err}
    }
    if props==nil||len(props)>0{
    clause:=""
    args:=[]any{arg}
    if props!=nil{clause=" AND property"+selection;args=append(args,encoded(props))}
    err=each(tx,`SELECT item,property,IFNULL(scalar,''),IFNULL(target,''),extras
        FROM entries WHERE item`+selection+clause+` ORDER BY item,property,position`,func(r *sql.Rows)error{
        var id,p string
        var v Value
        var extras []byte
        if e:=r.Scan(&id,&p,&v.Text,&v.Target,&extras);e!=nil{return e}
        i:=index[id]
        if i==nil||json.Unmarshal(extras,&v.Extras)!=nil{return Invalid}
        i.Values[p]=append(i.Values[p],v)
        return nil
    },args...)
    if err!=nil{return nil,err}
    }
    items:=make([]*Item,0,len(ids))
    for _,id:=range ids{
        if index[id]==nil{return nil,Missing}
        items=append(items,index[id])
    }
    return items,nil
}
