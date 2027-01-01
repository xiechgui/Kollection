// Package workflow evaluates ordered references without running user code.
package workflow

import (
    "encoding/json"
    "fmt"
    "math"
    "regexp"
    "strconv"
    "strings"
)

type Input struct {
    Source string `json:"source"`
    Value string `json:"value,omitempty"`
    Field string `json:"field,omitempty"`
}
type Condition struct {
    Source string `json:"source"`
    Field string `json:"field"`
    Op string `json:"op"`
    Value string `json:"value,omitempty"`
}
type Node struct {
    Key string `json:"key"`
    Input Input `json:"input"`
    When *Condition `json:"when,omitempty"`
    Confirm bool `json:"confirm,omitempty"`
}
type Results map[string]map[string]any

var stepKey=regexp.MustCompile("^[a-z][a-z0-9_-]{0,31}$")
var field=regexp.MustCompile(`^[a-zA-Z0-9_-]+([.][a-zA-Z0-9_-]+){0,11}$`)
func validPath(s string)bool{return len(s)<=256&&field.MatchString(s)}
func numeric(s string)(float64,bool){
    n,e:=strconv.ParseFloat(s,64)
    return n,e==nil&&!math.IsNaN(n)&&!math.IsInf(n,0)
}

// References must point strictly backward. Moving a card cannot silently
// change its reference to another provider.
func (n Node) Valid(prior map[string]bool)bool{
    if !stepKey.MatchString(n.Key)||prior[n.Key]||n.Key=="run"||n.Key=="fixed"||n.Key=="none"{return false}
    i:=n.Input
    if len(i.Value)>8192||strings.ContainsRune(i.Value,0){return false}
    switch i.Source{
    case "none","run":if i.Value!=""||i.Field!=""{return false}
    case "fixed":if i.Field!=""{return false}
    default:if !prior[i.Source]||!validPath(i.Field)||i.Value!=""{return false}
    }
    if w:=n.When;w!=nil{
        if !prior[w.Source]||!validPath(w.Field)||len(w.Value)>1024{return false}
        switch w.Op{
        case "exists","missing","eq","ne":
        case "gt","lt":if _,ok:=numeric(w.Value);!ok{return false}
        default:return false
        }
    }
    return true
}
func (out Results) lookup(source,path string)(any,bool){
    var v any=out[source]
    for _,key:=range strings.Split(path,"."){
        switch x:=v.(type){
        case map[string]any:v=x[key]
        case []any:
            i,e:=strconv.Atoi(key)
            if e!=nil||i<0||i>=len(x){return nil,false}
            v=x[i]
        default:return nil,false
        }
    }
    return v,v!=nil
}
func scalar(v any)(string,bool){
    switch v.(type){
    case string,json.Number,bool:return fmt.Sprint(v),true
    default:return "",false
    }
}
func (out Results) Matches(w *Condition)bool{
    if w==nil{return true}
    v,ok:=out.lookup(w.Source,w.Field)
    if w.Op=="missing"{return !ok}
    if w.Op=="exists"{return ok}
    s,ok:=scalar(v)
    if !ok{return false}
    switch w.Op{
    case "eq":return s==w.Value
    case "ne":return s!=w.Value
    case "gt","lt":
        a,x:=numeric(s)
        b,y:=numeric(w.Value)
        return x&&y&&(w.Op=="gt"&&a>b||w.Op=="lt"&&a<b)
    }
    return false
}
func (out Results) Resolve(i Input,run string)(string,bool){
    switch i.Source{
    case "none":return "",true
    case "run":return run,true
    case "fixed":return i.Value,true
    }
    v,_:=out.lookup(i.Source,i.Field)
    return scalar(v)
}
