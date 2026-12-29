// Package settings validates external plugin forms and merges launch options.
// Storage, credentials and the process host belong to the application.
package settings

import (
    "encoding/json"
    "errors"
    "regexp"
    "slices"
    "strings"
)

type Definition struct {
    Version int `json:"version"`
    Groups []Group `json:"groups"`
}
type Group struct {
    Name string `json:"name"`
    Fields []Field `json:"fields"`
}
type Field struct {
    Key string `json:"key"`
    Label string `json:"label"`
    Help string `json:"help,omitempty"`
    Type string `json:"type"`
    Required bool `json:"required,omitempty"`
    Default any `json:"default,omitempty"`
    Min *int `json:"min,omitempty"`
    Max *int `json:"max,omitempty"`
    Options []string `json:"options,omitempty"`
}
type Values map[string]any
type Fields map[string]Field

var key = regexp.MustCompile("^[a-z][a-zA-Z0-9_]{0,47}$")
var ErrInvalid = errors.New("invalid plugin settings")

func label(s string) bool {
    return strings.TrimSpace(s)!="" && len([]rune(s))<=100 && !strings.ContainsAny(s,"\r\n\x00")
}
func (d *Definition) Compile() (Fields,error) {
    fields:=Fields{}
    if d==nil {return fields,nil}
    if d.Version!=1 || len(d.Groups)<1 || len(d.Groups)>12 {return nil,ErrInvalid}
    for _,g:=range d.Groups {
        if !label(g.Name) || len(g.Fields)==0 {return nil,ErrInvalid}
        for _,f:=range g.Fields {
            if !key.MatchString(f.Key) || f.Key=="constructor" || f.Key=="prototype" || !label(f.Label) ||
                len(f.Help)>1024 || len(fields)>=64 || fields[f.Key].Key!="" {return nil,ErrInvalid}
            if f.Type!="integer" && (f.Min!=nil || f.Max!=nil) || f.Type!="enum" && f.Options!=nil {return nil,ErrInvalid}
            switch f.Type {
            case "text","path","boolean":
            case "integer":
                if f.Min!=nil && f.Max!=nil && *f.Min>*f.Max {return nil,ErrInvalid}
            case "enum":
                if len(f.Options)<1 || len(f.Options)>64 {return nil,ErrInvalid}
                for i,v:=range f.Options {if !label(v)||slices.Contains(f.Options[:i],v){return nil,ErrInvalid}}
            case "password":
                if f.Default!=nil {return nil,ErrInvalid}
            default:return nil,ErrInvalid
            }
            if f.Default!=nil && !f.Accepts(f.Default) {return nil,ErrInvalid}
            fields[f.Key]=f
        }
    }
    return fields,nil
}

func (f Field) Accepts(v any) bool {
    switch f.Type {
    case "boolean":
        _,ok:=v.(bool)
        return ok
    case "integer":
        n,ok:=v.(json.Number)
        if !ok {return false}
        i,err:=n.Int64()
        return err==nil && i>=-9007199254740991 && i<=9007199254740991 &&
            (f.Min==nil || i>=int64(*f.Min)) && (f.Max==nil || i<=int64(*f.Max))
    case "enum":
        s,ok:=v.(string)
        return ok && slices.Contains(f.Options,s)
    case "text","path","password":
        s,ok:=v.(string)
        return ok && len(s)<=8192 && !strings.ContainsAny(s,"\x00\r\n") &&
            (!(f.Required || f.Type=="password") || strings.TrimSpace(s)!="")
    }
    return false
}

// Passwords are supplied separately, never accepted from replayable layers.
func (fields Fields) Resolve(secrets map[string]string, layers ...Values) (Values,error) {
    out:=Values{}
    for k,f:=range fields {
        if f.Default!=nil {out[k]=f.Default}
    }
    for _,layer:=range layers {
        for k,v:=range layer {
            f,ok:=fields[k]
            if !ok || f.Type=="password" || !f.Accepts(v) {return nil,ErrInvalid}
            out[k]=v
        }
    }
    for k,v:=range secrets {
        f:=fields[k]
        if f.Type!="password" || !f.Accepts(v) {return nil,ErrInvalid}
        out[k]=v
    }
    for k,f:=range fields {
        if f.Required && out[k]==nil {return nil,ErrInvalid}
    }
    return out,nil
}
