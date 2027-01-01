package main

import (
    "database/sql"
    "encoding/json"
    "errors"
    "maps"
    "regexp"
    "slices"
    "strings"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

// The package declares local aliases. Only the installation in a particular
// library stores selected IDs. Neither a name nor a tag path is an identifier.
type bindingSpec struct{
    Key string `json:"key"`
    Label string `json:"label"`
    Fields []fieldSpec `json:"fields"`
}
type fieldSpec struct{
    Key string `json:"key"`
    Label string `json:"label"`
    Kind string `json:"kind"`
    Mode string `json:"mode"`
    Required bool `json:"required"`
    Target string `json:"target,omitempty"`
}
type binding struct{
    Tag string `json:"tag"`
    Fields map[string]string `json:"fields"`
}
type mapping map[string]binding

var aliasPattern=regexp.MustCompile("^[a-z][a-z0-9_]{0,47}$")
var errMapping=errors.New("invalid field mapping")

func validAlias(key,label string)bool{
    return aliasPattern.MatchString(key)&&key!="constructor"&&key!="prototype"&&
        strings.TrimSpace(label)!=""&&len([]rune(label))<=80&&!strings.ContainsAny(label,"\r\n\x00")
}
func validSpecs(specs []bindingSpec)bool{
    groups:=map[string]bool{}
    if len(specs)>16{return false}
    for _,g:=range specs{
        if !validAlias(g.Key,g.Label)||groups[g.Key]||g.Fields==nil||len(g.Fields)>64{return false}
        groups[g.Key]=true
    }
    for _,g:=range specs{
        seen:=map[string]bool{}
        for _,f:=range g.Fields{
            if !validAlias(f.Key,f.Label)||seen[f.Key]{return false}
            seen[f.Key]=true
            switch f.Kind{
            case "text","long","integer","decimal","date","datetime","boolean","url","enum","reference":
            default:return false
            }
            if !slices.Contains([]string{"single","list","set"},f.Mode){return false}
            if f.Target!=""&&(f.Kind!="reference"||!groups[f.Target]){return false}
        }
    }
    return true
}

func sameMapping(a,b mapping)bool{
    return maps.EqualFunc(a,b,func(x,y binding)bool{return x.Tag==y.Tag&&maps.Equal(x.Fields,y.Fields)})
}
func (m mapping) uses(id string)bool{
    for _,g:=range m{
        if g.Tag==id{return true}
        for _,value:=range g.Fields{if value==id{return true}}
    }
    return false
}

// Include inherited fields; a reference restricted to a parent also accepts
// any mapped target below that parent.
func checkMapping(schema *c.State,specs []bindingSpec,m mapping)error{
    if len(specs)!=len(m){return errMapping}
    if len(specs)==0{return nil}
    parents:=map[string]string{}
    fields:=map[string]c.Property{}
    for _,t:=range schema.Tags{parents[t.ID]=t.Parent}
    for _,p:=range schema.Properties{fields[p.ID]=p}
    includes:=func(tag,ancestor string)bool{
        for n:=0;tag!=""&&n<=len(parents);n++{
            if tag==ancestor{return true}
            tag=parents[tag]
        }
        return false
    }
    for _,g:=range specs{
        b,ok:=m[g.Key]
        if !ok{return errMapping}
        if _,ok=parents[b.Tag];!ok{return errMapping}
        used:=map[string]bool{}
        for _,f:=range g.Fields{
            id,selected:=b.Fields[f.Key]
            if !selected&&!f.Required{continue}
            p,found:=fields[id]
            if !found||used[id]||!includes(b.Tag,p.Owner)||p.Kind!=f.Kind||p.Mode!=f.Mode{return errMapping}
            if f.Target!=""&&p.Target!=""&&!includes(m[f.Target].Tag,p.Target){return errMapping}
            used[id]=true
        }
        if len(used)!=len(b.Fields){return errMapping}
    }
    return nil
}

// Export only explicitly chosen IDs and the type contract, not the library schema.
func runtimeMapping(specs []bindingSpec,m mapping)map[string]any{
    out:=map[string]any{}
    for _,g:=range specs{
        b:=m[g.Key]
        fields:=map[string]any{}
        for _,f:=range g.Fields{
            if id:=b.Fields[f.Key];id!=""{
                fields[f.Key]=map[string]string{"id":id,"kind":f.Kind,"mode":f.Mode}
            }
        }
        out[g.Key]=map[string]any{"tag":b.Tag,"fields":fields}
    }
    return out
}
func saveApproval(db *sql.DB,p *candidate,a pluginAction,repairs map[string]mapping)error{
    tx,e:=db.Begin()
    if e!=nil{return e}
    defer tx.Rollback()
    meta,_:=json.Marshal(approvedManifest{manifest:p.manifest,Shared:a.Shared,AutoStart:a.AutoStart})
    rights,_:=json.Marshal(a.Permissions)
    raw,_:=json.Marshal(a.Mapping)
    if _,e=tx.Exec("INSERT OR REPLACE INTO installed_plugins VALUES(?,?,?,?)",
        p.ID,string(meta),p.Fingerprint,string(rights));e!=nil{return e}
    if _,e=tx.Exec("INSERT OR REPLACE INTO plugin_mappings VALUES(?,?)",p.ID,string(raw));e!=nil{return e}
    if p.FileImport!=nil{
        for _,field:=range []string{"locations","pending","fingerprint","source"}{
            role:="file"
            if field=="source"{role="media"}
            id:=a.Mapping[role].Fields[field]
            if id!=""{
                if _,e=tx.Exec("INSERT OR IGNORE INTO search_exclusions(property) VALUES(?)",id);e!=nil{return e}
            }
        }
    }
    for id,m:=range repairs{
        data,err:=json.Marshal(m)
        if err!=nil{return err}
        res,err:=tx.Exec("UPDATE plugin_mappings SET data=? WHERE plugin=?",string(data),id)
        if err!=nil{return err}
        if n,err:=res.RowsAffected();err!=nil||n!=1{return errMapping}
    }
    return tx.Commit()
}
func(l *Library) invalidateBindings(changes []c.Change){
    for _,change:=range changes{
        if change.Kind!="tag.deleted"&&change.Kind!="property.deleted"{continue}
        for id,run:=range l.running{
            if run.mapping.uses(change.ID){
                l.stopPlugin(id)
                l.record(id,"error","绑定的标签或属性已删除，请重新配置字段映射")
            }
        }
    }
}
