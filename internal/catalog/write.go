package catalog

import (
    "database/sql"
    "math"
    "net/url"
    "slices"
    "strconv"
    "strings"
    "time"
)

// Apply returns a consistent snapshot from the same transaction as the write.
// The alpha client edits one snapshot at a time, including schema changes.
func Apply(db *sql.DB,c Command)(*State,error){
    tx,err:=db.Begin()
    if err!=nil{return nil,err}
    defer tx.Rollback()
    state,err:=snapshot(tx)
    if err!=nil{return nil,err}
    if c.Op=="read" {return state,nil}
    if c.Revision!=state.Revision {return nil,Conflict}
    now:=time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
    switch c.Op {
    case "tag": err=state.tag(tx,c.Tag)
    case "property": err=state.property(tx,c.Property)
    case "save": err=state.save(tx,c.Item,now)
    case "deleteTag","deleteProperty","deleteItem": err=state.remove(tx,c.Op,c.ID,now)
    case "starter": err=starter(tx,state)
    default: return nil,Invalid
    }
    if err!=nil{return nil,err}
    if _,err=tx.Exec("UPDATE catalog SET revision=revision+1");err!=nil{return nil,err}
    out,err:=snapshot(tx)
    if err!=nil{return nil,err}
    return out,tx.Commit()
}

func(s *State) hasTag(id string)bool{
    return slices.ContainsFunc(s.Tags,func(t Tag)bool{return t.ID==id})
}
func(s *State) tag(tx *sql.Tx,t Tag)error{
    t.Name=strings.TrimSpace(t.Name)
    if !valid(t.Name)||t.Parent!=""&&!s.hasTag(t.Parent){return Invalid}
    for _,other:=range s.Tags{
        if other.ID!=t.ID&&other.Parent==t.Parent&&strings.EqualFold(other.Name,t.Name){return Duplicate}
        // A move can drop inherited data. Only allow renaming here.
        if other.ID==t.ID&&other.Parent!=t.Parent{return Invalid}
    }
    if t.ID!=""{
        if !s.hasTag(t.ID){return Invalid}
        _,err:=tx.Exec("UPDATE tags SET name=? WHERE id=?",t.Name,t.ID)
        return err
    }
    _,err:=tx.Exec("INSERT INTO tags VALUES(?,?,?)",uid(),t.Name,optional(t.Parent))
    return err
}

func(s *State) property(tx *sql.Tx,p Property)error{
    p.Name=strings.TrimSpace(p.Name)
    if p.ID!=""||!valid(p.Name)||!s.hasTag(p.Owner){return Invalid}
    for _,q:=range s.Properties{
        if q.Owner==p.Owner&&strings.EqualFold(q.Name,p.Name){return Duplicate}
    }
    switch p.Kind{
    case "text","long","integer","decimal","date","boolean","url","enum","reference":
    default:return Invalid
    }
    if p.Mode!="single"&&p.Mode!="set"&&p.Mode!="list"{return Invalid}
    if (p.Kind=="enum")!=(len(p.Options)>0){return Invalid}
    if p.Kind!="reference"&&(p.Target!=""||p.Reverse!=""||len(p.Extras)>0){return Invalid}
    if p.Target!=""&&!s.hasTag(p.Target)||p.Reverse!=""&&!valid(p.Reverse){return Invalid}
    if p.Extras==nil{p.Extras=[]string{}}
    if p.Options==nil{p.Options=[]string{}}
    for _,group:=range [][]string{p.Options,p.Extras}{
        seen:=map[string]bool{}
        for n,a:=range group{
            a=strings.TrimSpace(a)
            if !valid(a)||seen[a]{return Invalid}
            seen[a]=true
            group[n]=a
        }
    }
    _,err:=tx.Exec("INSERT INTO properties VALUES(?,?,?,?,?,?,?,?,?)",uid(),p.Owner,p.Name,p.Kind,
        p.Mode,encoded(p.Options),optional(p.Target),p.Reverse,encoded(p.Extras))
    return err
}

func(s *State) inherited(tags []string) (map[string]bool,error){
    parents:=map[string]string{}
    for _,t:=range s.Tags{parents[t.ID]=t.Parent}
    access:=map[string]bool{}
    direct:=map[string]bool{}
    for _,id:=range tags{
        if id==""||direct[id]{return nil,Invalid}
        direct[id]=true
        for id!=""&&!access[id]{
            next,ok:=parents[id]
            if !ok{return nil,Invalid}
            access[id]=true
            id=next
        }
    }
    return access,nil
}

func normalize(p Property,v *Value)(string,error){
    if p.Kind=="reference"{
        if v.Text!=""||v.Target==""||len(v.Extras)>len(p.Extras){return "",Invalid}
        return v.Target,nil
    }
    if v.Target!=""||len(v.Extras)>0||strings.TrimSpace(v.Text)==""{return "",Invalid}
    x:=v.Text
    switch p.Kind{
    case "integer":
        n,e:=strconv.ParseInt(x,10,64)
        if e!=nil{return "",Invalid}
        v.Text=strconv.FormatInt(n,10)
    case "decimal":
        n,e:=strconv.ParseFloat(x,64)
        if e!=nil||math.IsNaN(n)||math.IsInf(n,0)||strings.ContainsAny(x,"_xX"){return "",Invalid}
        if n==0{n=0}
        v.Text=strconv.FormatFloat(n,'g',-1,64)
    case "date":
        if _,e:=time.Parse(time.DateOnly,x);e!=nil{return "",Invalid}
    case "boolean":
        if x!="true"&&x!="false"{return "",Invalid}
    case "enum":
        if !slices.Contains(p.Options,x){return "",Invalid}
    case "url":
        u,e:=url.Parse(x)
        if e!=nil||u.Hostname()==""||u.Scheme!="https"&&u.Scheme!="http"{return "",Invalid}
    }
    return v.Text,nil
}

func(s *State) save(tx *sql.Tx,i Item,now string)error{
    i.Name=strings.TrimSpace(i.Name)
    if !valid(i.Name){return Invalid}
    access,err:=s.inherited(i.Tags)
    if err!=nil{return err}
    items:=map[string]*Item{}
    for _,other:=range s.Items{items[other.ID]=other}
    defs:=map[string]Property{}
    for _,p:=range s.Properties{defs[p.ID]=p}
    if i.ID==""{
        i.ID=uid()
        if _,err=tx.Exec("INSERT INTO items VALUES(?,?,?,?,1)",i.ID,i.Name,now,now);err!=nil{return err}
    }else{
        if items[i.ID]==nil||items[i.ID].Revision!=i.Revision{return Conflict}
        // A target must remain eligible for existing incoming references.
        for _,other:=range s.Items{
            for id,values:=range other.Values{
                if required:=defs[id].Target;required!=""&&!access[required]{
                    for _,v:=range values{if v.Target==i.ID{return InUse}}
                }
            }
        }
        if _,err=tx.Exec("UPDATE items SET name=?,updated_at=?,revision=revision+1 WHERE id=?",i.Name,now,i.ID);err!=nil{return err}
        if _,err=tx.Exec("DELETE FROM item_tags WHERE item=?",i.ID);err!=nil{return err}
        if _,err=tx.Exec("DELETE FROM entries WHERE item=?",i.ID);err!=nil{return err}
    }
    for _,id:=range i.Tags{
        if _,err=tx.Exec("INSERT INTO item_tags VALUES(?,?)",i.ID,id);err!=nil{return err}
    }
    for id,values:=range i.Values{
        p,ok:=defs[id]
        if !ok||!access[p.Owner]||p.Mode=="single"&&len(values)>1{return Invalid}
        seen:=map[string]bool{}
        for pos,v:=range values{
            key,e:=normalize(p,&v)
            if e!=nil{return e}
            if p.Mode=="set"&&seen[key]{return Duplicate}
            seen[key]=true
            var scalar any=v.Text
            if p.Kind=="reference"{
                target:=items[v.Target]
                if target==nil||v.Target==i.ID{return Invalid}
                allowed,e:=s.inherited(target.Tags)
                if e!=nil||p.Target!=""&&!allowed[p.Target]{return Invalid}
                scalar=nil
            }
            if v.Extras==nil{v.Extras=[]string{}}
            if _,err=tx.Exec("INSERT INTO entries VALUES(?,?,?,?,?,?)",i.ID,id,pos,scalar,optional(v.Target),encoded(v.Extras));err!=nil{return err}
        }
    }
    return nil
}

func(s *State) remove(tx *sql.Tx,op,id,now string)error{
    var err error
    switch op{
    case "deleteTag":
        if !s.hasTag(id){return Invalid}
        for _,t:=range s.Tags{if t.Parent==id{return InUse}}
        for _,p:=range s.Properties{if p.Target==id&&p.Owner!=id{return InUse}}
        _,err=tx.Exec(`UPDATE items SET updated_at=?,revision=revision+1 WHERE id IN
            (SELECT item FROM item_tags WHERE tag=?)`,now,id)
        if err==nil{_,err=tx.Exec("DELETE FROM tags WHERE id=?",id)}
        if err!=nil{return err}
        // A sibling or a direct assignment can still supply an ancestor.
        const effective=`WITH RECURSIVE active(item,tag) AS (
            SELECT item,tag FROM item_tags UNION
            SELECT a.item,t.parent FROM active a JOIN tags t ON t.id=a.tag WHERE t.parent IS NOT NULL
        ) `
        _,err=tx.Exec(effective+`DELETE FROM entries WHERE NOT EXISTS (
            SELECT 1 FROM active a JOIN properties p ON a.tag=p.owner
            WHERE a.item=entries.item AND p.id=entries.property)`)
        if err!=nil{return err}
        var broken int
        err=tx.QueryRow(effective+`SELECT count(*) FROM entries e JOIN properties p ON e.property=p.id
            WHERE p.target IS NOT NULL AND NOT EXISTS (
                SELECT 1 FROM active a WHERE a.item=e.target AND a.tag=p.target)`).Scan(&broken)
        if broken>0{return InUse}
    case "deleteProperty":
        if !slices.ContainsFunc(s.Properties,func(p Property)bool{return p.ID==id}){return Invalid}
        _,err=tx.Exec(`UPDATE items SET updated_at=?,revision=revision+1 WHERE id IN
            (SELECT item FROM entries WHERE property=?)`,now,id)
        if err==nil{_,err=tx.Exec("DELETE FROM properties WHERE id=?",id)}
    case "deleteItem":
        var n int
        if err=tx.QueryRow("SELECT count(*) FROM entries WHERE target=?",id).Scan(&n);err!=nil{return err}
        if n>0{return InUse}
        result,e:=tx.Exec("DELETE FROM items WHERE id=?",id)
        if e!=nil{return e}
        if n,_:=result.RowsAffected();n!=1{return Invalid}
    }
    return err
}
