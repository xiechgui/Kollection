package main

import (
    "net/http"
    "slices"
    "strings"
    "time"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

// Each lease borrows its granting session's connection. Only that session can
// keep the connection alive. Keys never enter API listings or disk storage.
var scopes=[]string{"item.read","item.create","item.update","item.delete","schema.read","schema.write","schema.delete","events.subscribe","resource.read","resource.write","resource.delete","capability.read","capability.invoke"}

type lease struct {
    ID string `json:"id"`
    Name string `json:"name"`
    Permissions []string `json:"permissions"`
    Created time.Time `json:"created"`
    Managed bool `json:"managed"`
    owner string
    cancel func()
}

func validScopes(list,allowed []string)bool{
    if len(list)==0||len(list)>len(scopes){return false}
    for i,name:=range list{
        if !slices.Contains(scopes,name)||!slices.Contains(allowed,name)||slices.Contains(list[:i],name){return false}
    }
    return true
}

func(l *Library) issue(owner,name string,rights []string,managed bool)(string,*lease,error){
    name=strings.TrimSpace(name)
    if len(l.leases)>=64{return "",nil,errInUse}
    if name==""||len([]rune(name))>64||strings.ContainsAny(name,"\x00\r\n")||!validScopes(rights,scopes){return "",nil,invalid}
    if l.leases==nil{l.leases=map[string]*lease{}}
    grant:=&lease{ID:randomKey(12),Name:name,Permissions:slices.Clone(rights),Created:time.Now().UTC(),owner:owner,Managed:managed}
    key:=l.book.ID+".p"+randomKey(32)
    l.leases[key]=grant
    return key,grant,nil
}
func(l *Library) closeStreams(token string){
    for ch,owner:=range l.streams{if owner==token{delete(l.streams,ch);close(ch)}}
}
func(l *Library) revoke(key string){
    if g:=l.leases[key];g!=nil{
        delete(l.leases,key)
        l.closeStreams(key)
        if g.cancel!=nil{g.cancel()}
        for _,child:=range l.running{
            if child.task.Caller==g.ID{l.revoke(child.key)}
        }
    }
}
func(l *Library) access(token string)(Session,*lease,bool){
    g:=l.leases[token]
    if g!=nil{token=g.owner}
    sess,ok:=l.sessions[token]
    return sess,g,ok&&time.Now().Before(sess.until)
}
func(g *lease) may(scope string)bool{
    return g==nil||slices.Contains(g.Permissions,scope)
}
func(g *lease) authorize(b c.Batch)bool{
    if g==nil{return true}
    for _,op:=range b.Operations{
        switch op.Op{
        case "item.create","item.update","item.delete":
            if !g.may(op.Op){return false}
        case "tag.create","tag.rename","property.create","property.rename":
            if !g.may("schema.write"){return false}
        case "tag.delete","property.delete":
            if !g.may("schema.delete"){return false}
        default:return false
        }
    }
    return true
}

func(l *Library) credentials(r *http.Request,owner,path string)(any,error){
    switch {
    case path=="credentials"&&r.Method=="GET":
        out:=[]*lease{}
        for _,g:=range l.leases{if !g.Managed{out=append(out,g)}}
        slices.SortFunc(out,func(a,b *lease)int{return b.Created.Compare(a.Created)})
        return out,nil
    case path=="credentials"&&r.Method=="POST":
        var input struct{Name string `json:"name"`;Permissions []string `json:"permissions"`}
        if body(r,&input)!=nil{return nil,invalid}
        key,g,e:=l.issue(owner,input.Name,input.Permissions,false)
        if e!=nil{return nil,e}
        return map[string]any{"credential":g,"token":key},nil
    case strings.HasPrefix(path,"credentials/")&&r.Method=="DELETE":
        for key,g:=range l.leases{
            if !g.Managed&&path=="credentials/"+g.ID{
                l.revoke(key)
                return map[string]bool{"revoked":true},nil
            }
        }
    }
    return nil,c.Missing
}
