package catalog

import (
    "database/sql"
    "regexp"
    "strings"
    "time"
)

// Operations share validation and transaction boundaries with REST writes.
type Changes struct {
    Name *string `json:"name,omitempty"`
    Tags []string `json:"tags,omitempty"`
    Values map[string][]Value `json:"values,omitempty"`
    Revision int64 `json:"revision,omitempty"`
}
type Operation struct {
    Op string `json:"op"`
    As string `json:"as,omitempty"`
    ID string `json:"id,omitempty"`
    Changes
    Tag *Tag `json:"tag,omitempty"`
    Property *Property `json:"property,omitempty"`
}
type Batch struct {
    Atomic bool `json:"atomic"`
    Revision *int64 `json:"revision,omitempty"`
    Operations []Operation `json:"operations"`
}
type Change struct {
    Resource string `json:"resource,omitempty"`
    Kind string `json:"type"`
    ID string `json:"id"`
    Alias string `json:"as,omitempty"`
    Revision int64 `json:"revision,omitempty"`
}
type Receipt struct {
    Revision int64 `json:"revision"`
    Results []Change `json:"results"`
}
var aliasName=regexp.MustCompile("^[a-zA-Z][a-zA-Z0-9_]{0,47}$")

// Aliases resolve only in ID positions. Names, text and credits stay literal.
func (op *Operation) resolve(ids map[string]string)error{
    var err error
    resolve:=func(x string)string{
        if !strings.HasPrefix(x,"$"){return x}
        id,ok:=ids[x[1:]]
        if !ok{err=Invalid}
        return id
    }
    op.ID=resolve(op.ID)
    if op.Tag!=nil{op.Tag.Parent=resolve(op.Tag.Parent)}
    if p:=op.Property;p!=nil{
        p.Owner=resolve(p.Owner)
        p.Target=resolve(p.Target)
    }
    for n,id:=range op.Tags{op.Tags[n]=resolve(id)}
    if op.Values!=nil{
        out:=map[string][]Value{}
        for k,vs:=range op.Values{
            id:=resolve(k)
            if _,ok:=out[id];ok{return Invalid}
            for n:=range vs{vs[n].Target=resolve(vs[n].Target)}
            out[id]=vs
        }
        op.Values=out
    }
    return err
}

func Execute(db *sql.DB,b Batch)(*Receipt,error){
    if !b.Atomic||len(b.Operations)==0||len(b.Operations)>200{return nil,Invalid}
    tx,e:=db.Begin()
    if e!=nil{return nil,e}
    defer tx.Rollback()
    s,e:=schemaState(tx)
    if e!=nil{return nil,e}
    if b.Revision!=nil&&*b.Revision!=s.Revision{return nil,Conflict}
    result:=&Receipt{Revision:s.Revision+1}
    ids:=map[string]string{}
    for _,op:=range b.Operations{
        if op.As!=""&&(!aliasName.MatchString(op.As)||ids[op.As]!=""||!strings.HasSuffix(op.Op,".create")){return nil,Invalid}
        if e=op.resolve(ids);e!=nil{return nil,e}
        schema:=strings.HasPrefix(op.Op,"tag.")||strings.HasPrefix(op.Op,"property.")
        if schema&&b.Revision==nil{return nil,Conflict}
        if strings.HasPrefix(op.ID,"$")||op.ID!=""&&strings.HasSuffix(op.Op,".create"){return nil,Invalid}
        if op.ID!=""&&op.Revision==0&&strings.HasPrefix(op.Op,"item.")&&idsContain(ids,op.ID){
            if e=tx.QueryRow("SELECT revision FROM items WHERE id=?",op.ID).Scan(&op.Revision);e!=nil{return nil,Invalid}
        }
        change,err:=s.run(tx,op)
        if err!=nil{return nil,err}
        if op.As!=""{ids[op.As]=change.ID}
        result.Results=append(result.Results,change)
        if schema{
            s,e=schemaState(tx)
            if e!=nil{return nil,e}
        }
    }
    if _,e=tx.Exec("UPDATE catalog SET revision=?",result.Revision);e!=nil{return nil,e}
    if e=tx.Commit();e!=nil{return nil,e}
    return result,nil
}
func idsContain(ids map[string]string,id string)bool{
    for _,x:=range ids{if x==id{return true}}
    return false
}
func (s *State) run(tx *sql.Tx,op Operation)(Change,error){
    now:=time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
    c:=Change{ID:op.ID,Alias:op.As}
    var e error
    if op.Op!="tag.create"&&op.Tag!=nil||op.Op!="property.create"&&op.Property!=nil{return c,Invalid}
    if op.Op!="item.create"&&op.Op!="item.update"&&(op.Tags!=nil||op.Values!=nil){return c,Invalid}
    if !strings.HasSuffix(op.Op,".create")&&op.ID==""{return c,Invalid}
    switch op.Op{
    case "tag.create":
        if op.Tag==nil||op.Tag.ID!=""{return c,Invalid}
        e=s.tag(tx,*op.Tag)
        c.Kind="tag.created"
    case "property.create":
        if op.Property==nil{return c,Invalid}
        e=s.property(tx,*op.Property)
        c.Kind="property.created"
    case "tag.rename","property.rename":
        if op.Name==nil||!valid(*op.Name){return c,Invalid}
        name:=strings.TrimSpace(*op.Name)
        if op.Op=="tag.rename"{
            for _,t:=range s.Tags{
                if t.ID==op.ID{t.Name=name;c.Kind="tag.updated";return c,s.tag(tx,t)}
            }
        }else{
            for _,p:=range s.Properties{
                if p.ID!=op.ID{continue}
                for _,q:=range s.Properties{
                    if p.ID!=q.ID&&q.Owner==p.Owner&&strings.EqualFold(name,q.Name){return c,Duplicate}
                }
                c.Kind="property.updated"
                _,e=tx.Exec("UPDATE properties SET name=? WHERE id=?",name,p.ID)
                return c,e
            }
        }
        return c,Missing
    case "tag.delete","property.delete":
        if op.Op=="tag.delete"{c.Kind="tag.deleted";return c,s.remove(tx,"deleteTag",op.ID,now)}
        c.Kind="property.deleted"
        return c,s.remove(tx,"deleteProperty",op.ID,now)
    case "item.create","item.update","item.delete":
        i:=Item{Values:map[string][]Value{}}
        if op.Op=="item.create"{
            if op.Revision!=0{return c,Invalid}
            c.Kind="item.created"
        }else{
            items,err:=load(tx,[]string{op.ID})
            if err!=nil{return c,err}
            i=*items[0]
            if op.Revision!=i.Revision{return c,Conflict}
            if op.Op=="item.delete"{
                c.Kind="item.deleted"
                return c,s.remove(tx,"deleteItem",op.ID,now)
            }
            c.Kind="item.updated"
            if op.Name==nil&&op.Tags==nil&&op.Values==nil{return c,Invalid}
        }
        if op.Name!=nil{i.Name=*op.Name}
        if op.Tags!=nil{
            i.Tags=op.Tags
            allowed,err:=s.inherited(i.Tags)
            if err!=nil{return c,err}
            for _,p:=range s.Properties{if !allowed[p.Owner]{delete(i.Values,p.ID)}}
        }
        for id,vs:=range op.Values{
            if len(vs)==0{
                found:=false
                for _,p:=range s.Properties{if p.ID==id{found=true;break}}
                if !found{return c,Invalid}
                delete(i.Values,id)
            }else{i.Values[id]=vs}
        }
        e=s.save(tx,i,now)
        c.Revision=i.Revision+1
    default:return c,Invalid
    }
    if e==nil&&op.ID==""{
        table:=map[string]string{"tag.create":"tags","property.create":"properties","item.create":"items"}[op.Op]
        e=tx.QueryRow("SELECT id FROM "+table+" ORDER BY rowid DESC LIMIT 1").Scan(&c.ID)
    }
    return c,e
}
