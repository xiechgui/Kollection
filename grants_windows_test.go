package main

import (
    "encoding/json"
    "net/http/httptest"
    "strings"
    "testing"
    "time"
)

func pluginCall(t *testing.T,s *Shelf,key,method,path,raw string,status int)string{
    t.Helper()
    r:=httptest.NewRequest(method,"http://localhost/api/v1/"+path,strings.NewReader(raw))
    r.Header.Set("Content-Type","application/json")
    r.Header.Set("X-Kollection-Client","pretend-desktop")
    if key!=""{r.Header.Set("Authorization","Bearer "+key)}
    w:=httptest.NewRecorder()
    s.v1(w,r)
    if w.Code!=status{t.Fatalf("%s %s got %d want %d",method,path,w.Code,status)}
    return w.Body.String()
}
func grantFor(t *testing.T,s *Shelf,owner string,permissions ...string)(string,string){
    t.Helper()
    raw,_:=json.Marshal(map[string]any{"name":"integration","permissions":permissions})
    var result struct{Credential lease;Token string}
    if json.Unmarshal([]byte(call(t,s,owner,"POST","credentials",string(raw),200)),&result)!=nil||
        result.Token==""||result.Credential.ID==""{t.Fatal("issue failed")}
    return result.Token,result.Credential.ID
}
func TestLeastPrivilegeAndRevocation(t *testing.T){
    s,owner:=apiTest(t)
    pluginCall(t,s,"","POST","libraries/public/unlock","{}",403)
    call(t,s,owner,"POST","credentials",`{"name":"bad","permissions":["admin"]}`,400)
    key,id:=grantFor(t,s,owner,"item.read")
    if strings.Contains(call(t,s,owner,"GET","credentials","",200),key){t.Fatal("key in list")}
    pluginCall(t,s,key,"GET","items","",200)
    pluginCall(t,s,key,"POST","query","{}",200)
    for _,path:=range []string{"schema","credentials","libraries","tags","events"}{
        pluginCall(t,s,key,"GET",path,"",403)
    }
    pluginCall(t,s,key,"POST","items",`{"name":"test"}`,403)
    pluginCall(t,s,key,"POST","lock","",403)
    call(t,s,key,"GET","items","",403)
    call(t,s,owner,"DELETE","credentials/"+id,"",200)
    pluginCall(t,s,key,"GET","items","",403)
}
func TestCommandPermissionPreflight(t *testing.T){
    s,owner:=apiTest(t)
    key,_:=grantFor(t,s,owner,"item.create")
    pluginCall(t,s,key,"POST","commands",`{"atomic":true,"revision":0,"operations":[
        {"op":"item.create","name":"never"},{"op":"tag.create","tag":{"name":"disallowed"}}]}`,403)
    if !strings.Contains(call(t,s,owner,"GET","items","",200),`"total":0`){t.Fatal("partial batch")}
    pluginCall(t,s,key,"POST","items",`{"name":"A"}`,200)
    pluginCall(t,s,key,"GET","items","",403)
    call(t,s,owner,"POST","lock","",204)
    pluginCall(t,s,key,"POST","items",`{"name":"B"}`,403)
}
func TestGrantScopeAndExpiry(t *testing.T){
    s,owner:=apiTest(t)
    var b Book
    if json.Unmarshal([]byte(call(t,s,"","POST","libraries",`{"name":"hidden","hidden":true}`,200)),&b)!=nil{t.Fatal("library")}
    local:=shelfOpen(t,s,b.ID,"")
    key,_:=grantFor(t,s,local,"item.create","item.read")
    pluginCall(t,s,key,"POST","items",`{"name":"private"}`,200)
    if strings.Contains(call(t,s,owner,"GET","items","",200),"private"){t.Fatal("wrong db")}
    pluginCall(t,s,"public."+strings.Split(key,".")[1],"GET","items","",403)
    l:=s.find(b.ID).app
    before:=l.sessions[local]
    pluginCall(t,s,key,"GET","items","",200)
    if before.until!=l.sessions[local].until{t.Fatal("plugin prolonged unlock")}
    before.until=time.Now().Add(-time.Second)
    l.sessions[local]=before
    pluginCall(t,s,key,"GET","items","",403)
    l.expire()
    if len(l.leases)!=0{t.Fatal("stale key")}
}
