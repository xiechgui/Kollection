// Package capability describes one-shot operations published by external plugins.
package capability

import (
    "net/url"
    "regexp"
    "slices"
    "strings"
)

type Spec struct {
    ID string `json:"id"`
    Name string `json:"name"`
    Input string `json:"input"`
    Output string `json:"output"`
    Hosts []string `json:"hosts,omitempty"`
}
type Request struct {
    ID string `json:"id"`
    Input string `json:"input"`
    Value string `json:"value"`
}

var identifier=regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$`)
var label=regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
var itemID=regexp.MustCompile("^[a-zA-Z0-9]{1,128}$")

func Valid(defs []Spec) bool {
    if len(defs)>16{return false}
    seen:=map[string]bool{}
    for _,d:=range defs{
        if len(d.ID)>64||!identifier.MatchString(d.ID)||seen[d.ID]||
            len(d.Output)>64||!identifier.MatchString(d.Output)||
            strings.TrimSpace(d.Name)==""||len([]rune(d.Name))>64||strings.ContainsAny(d.Name,"\x00\r\n")||
            !slices.Contains([]string{"none","text","url","item"},d.Input)||
            len(d.Hosts)>32||d.Input!="url"&&len(d.Hosts)>0{return false}
        seen[d.ID]=true
        for i,host:=range d.Hosts{
            if len(host)>253||slices.Contains(d.Hosts[:i],host){return false}
            for _,part:=range strings.Split(host,"."){if !label.MatchString(part){return false}}
        }
    }
    return true
}
func (d Spec) Accepts(v string)bool{
    if len(v)>8192||strings.ContainsRune(v,0){return false}
    switch d.Input {
    case "none":return v==""
    case "text":return strings.TrimSpace(v)!=""
    case "item":return itemID.MatchString(v)
    case "url":
        u,e:=url.Parse(v)
        if e!=nil||u.User!=nil||u.Hostname()==""||strings.Contains(v,"\\")||
            u.Scheme!="http"&&u.Scheme!="https"{return false}
        h:=strings.ToLower(u.Hostname())
        for _,host:=range d.Hosts{
            if h==host||strings.HasSuffix(h,"."+host){return true}
        }
        return len(d.Hosts)==0
    }
    return false
}
