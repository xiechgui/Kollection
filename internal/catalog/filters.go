package catalog

import (
    "encoding/json"
    "fmt"
    "strings"
)

type Filter struct {
    And []Filter `json:"and,omitempty"`
    Or []Filter `json:"or,omitempty"`
    Not *Filter `json:"not,omitempty"`
    Tag string `json:"tag,omitempty"`
    Children bool `json:"includeChildren,omitempty"`
    Unreferenced bool `json:"unreferenced,omitempty"`
    Untagged bool `json:"untagged,omitempty"`
    Search string `json:"search,omitempty"`
    References string `json:"references,omitempty"`
    ReferencedBy string `json:"referencedBy,omitempty"`
    Property string `json:"property,omitempty"`
    Op string `json:"op,omitempty"`
    Value any `json:"value,omitempty"`
}
type builder struct {
    schema *State
    defs map[string]Property
    args []any
    nodes int
}
func (b *builder) bind(x any)string{
    b.args=append(b.args,x)
    return "?"
}
func (b *builder) compile(f Filter,depth int)(string,error){
    b.nodes++
    if depth>8||b.nodes>64{return "",Invalid}
    count:=0
    for _,yes:=range []bool{f.And!=nil,f.Or!=nil,f.Not!=nil,f.Tag!="",f.Search!="",f.Untagged,f.Unreferenced,
        f.References!="",f.ReferencedBy!="",f.Property!=""}{
        if yes{count++}
    }
    if count!=1||f.Children&&f.Tag==""||f.Property==""&&(f.Op!=""||f.Value!=nil){return "",Invalid}
    if f.Or!=nil||f.And!=nil{
        children,join:=f.And," AND "
        if f.Or!=nil{children,join=f.Or," OR "}
        if len(children)==0{return "",Invalid}
        parts:=[]string{}
        for _,sub:=range children{
            q,e:=b.compile(sub,depth+1)
            if e!=nil{return "",e}
            parts=append(parts,q)
        }
        return "("+strings.Join(parts,join)+")",nil
    }
    if f.Not!=nil{
        q,e:=b.compile(*f.Not,depth+1)
        return "NOT ("+q+")",e
    }
    if f.Unreferenced{return "NOT EXISTS(SELECT 1 FROM entries WHERE target=i.id)",nil}
    if f.Untagged{return "NOT EXISTS(SELECT 1 FROM item_tags WHERE item=i.id)",nil}
    if f.Tag!=""{
        if !b.schema.hasTag(f.Tag){return "",Invalid}
        ids:=[]string{f.Tag}
        if f.Children{
            for _,t:=range b.schema.Tags{
                if t.ID==f.Tag{continue}
                access,e:=b.schema.inherited([]string{t.ID})
                if e!=nil{return "",e}
                if access[f.Tag]{ids=append(ids,t.ID)}
            }
        }
        b.bind(encoded(ids))
        return "i.id IN (SELECT item FROM item_tags WHERE tag IN (SELECT value FROM json_each(?)))",nil
    }
    if f.References!=""{return "i.id IN (SELECT item FROM entries WHERE target="+b.bind(f.References)+")",nil}
    if f.ReferencedBy!=""{return "i.id IN (SELECT target FROM entries WHERE item="+b.bind(f.ReferencedBy)+" AND target IS NOT NULL)",nil}
    if f.Search!=""{
        if len(f.Search)>512{return "",Invalid}
        for n:=0;n<5;n++{b.bind(f.Search)}
        return `(instr(lower(i.name),lower(?))>0 OR EXISTS(
            WITH RECURSIVE labels(id) AS (
              SELECT tag FROM item_tags WHERE item=i.id UNION
              SELECT t.parent FROM tags t JOIN labels l ON t.id=l.id WHERE t.parent IS NOT NULL
            ) SELECT 1 FROM tags WHERE id IN labels AND instr(lower(name),lower(?))>0)
            OR EXISTS(SELECT 1 FROM entries e LEFT JOIN items r ON r.id=e.target
              WHERE e.item=i.id AND e.property NOT IN (SELECT property FROM search_exclusions) AND (instr(lower(e.scalar),lower(?))>0 OR instr(lower(r.name),lower(?))>0
               OR EXISTS(SELECT 1 FROM json_each(e.extras) WHERE instr(lower(value),lower(?))>0))))`,nil
    }
    p,ok:=b.defs[f.Property]
    if !ok{return "",Invalid}
    exists:=func(cond string)string{
        return "EXISTS(SELECT 1 FROM entries e WHERE e.item=i.id AND e.property=?"+cond+")"
    }
    if f.Op=="exists"||f.Op=="isEmpty"{
        if f.Value!=nil{return "",Invalid}
        b.bind(p.ID)
        if f.Op=="isEmpty"{return "NOT "+exists(""),nil}
        return exists(""),nil
    }
    vals,multi:=f.Value.([]any)
    if !multi{vals=[]any{f.Value}}
    if len(vals)==0||len(vals)>64{return "",Invalid}
    list:=f.Op=="in"||f.Op=="notIn"||f.Op=="containsAll"||f.Op=="containsAny"||f.Op=="between"
    if multi!=list||f.Op=="between"&&len(vals)!=2{return "",Invalid}
    var parts []string
    for n,v:=range vals{
        switch v.(type){
        case string,json.Number,bool,float64:
        default:return "",Invalid
        }
        x:=fmt.Sprint(v)
        if p.Kind!="reference"{
            var e error
            x,e=normalize(p,&Value{Text:x})
            if e!=nil{return "",e}
        }else if !valid(x){return "",Invalid}
        term:="e.scalar"
        if p.Kind=="reference"{term="e.target"}
        op:=map[string]string{"eq":"=","ne":"=","gt":">","gte":">=","lt":"<","lte":"<=",
            "in":"=","notIn":"=","containsAny":"=","containsAll":"="}[f.Op]
        if f.Op=="between"{op=[]string{">=","<="}[n]}
        if f.Op!="between"||n==0{b.bind(p.ID)}
        cond:=""
        switch f.Op{
        case "contains","startsWith","endsWith":
            if f.Op=="contains"&&(p.Mode!="single"||p.Kind=="reference"){cond=term+"="+b.bind(x)
            }else{
                if p.Kind!="text"&&p.Kind!="long"&&p.Kind!="url"{return "",Invalid}
                switch f.Op{
                case "contains":cond="instr(lower(e.scalar),lower(?))>0"
                case "startsWith":cond="instr(lower(e.scalar),lower(?))=1"
                case "endsWith":cond="lower(substr(e.scalar,-length(?)))=lower(?)";b.bind(x)
                }
                b.bind(x)
            }
        default:
            if op==""{return "",Invalid}
            if op!="="&&p.Kind!="integer"&&p.Kind!="decimal"&&p.Kind!="date"&&p.Kind!="datetime"{return "",Invalid}
            cond=cast(term,p)+op+cast(b.bind(x),p)
        }
        if f.Op=="between"&&n==1{
            // Apply both bounds to the same value, even for lists.
            parts[0]=strings.TrimSuffix(parts[0],")")+" AND "+cond+")"
        }else{parts=append(parts,exists(" AND "+cond))}
    }
    if len(b.args)>900{return "",Invalid}
    join:=" OR "
    if f.Op=="containsAll"{join=" AND "}
    q:="("+strings.Join(parts,join)+")"
    if f.Op=="ne"||f.Op=="notIn"{q="NOT "+q}
    return q,nil
}
func cast(expr string,p Property)string{
    switch p.Kind{
    case "integer":return "CAST("+expr+" AS INTEGER)"
    case "decimal":return "CAST("+expr+" AS REAL)"
    }
    return expr
}
