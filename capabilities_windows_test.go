package main

import (
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "strings"
    "testing"

    capdef "github.com/xiechgui/Kollection/internal/capability"
)

func TestCapabilityContract(t *testing.T){
    d:=capdef.Spec{ID:"page.inspect",Name:"Inspect",Input:"url",Output:"metadata",Hosts:[]string{"example.org"}}
    if !capdef.Valid([]capdef.Spec{d})||capdef.Valid([]capdef.Spec{d,d})||!d.Accepts("https://www.example.org/path"){t.Fatal("contract")}
    for _,v:=range []string{"file:///a","https://badexample.org","https://example.org.bad","https://x@example.org","text"}{
        if d.Accepts(v){t.Fatal(v)}
    }
    if safeOutput(map[string]any{"ok":[]any{"secret!"}},"test",[]string{"secret"},0){t.Fatal("secret accepted")}
}

func TestCapabilityDelegation(t *testing.T){
    s,key:=apiTest(t)
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    unpackSample(t,s,"library-count")
    p:=candidateFor(t,s,key,"library-count")
    path:="plugins/library-count/"
    call(t,s,key,"POST",path+"install",actionFor(p,"item.read"),200)
    read,_:=grantFor(t,s,key,"item.read")
    token,_:=grantFor(t,s,key,"item.read","capability.read","capability.invoke")
    limited,_:=grantFor(t,s,key,"capability.read","capability.invoke")
    pluginCall(t,s,read,"GET","capabilities","",403)
    list:=func(token string)string{return strings.TrimSpace(pluginCall(t,s,token,"GET","capabilities?input=text","",200))}
    if list(token)!="[]"{t.Fatal("private provider")}
    var rows []provider
    if json.Unmarshal([]byte(call(t,s,key,"GET","capabilities?input=text","",200)),&rows)!=nil||len(rows)!=1{t.Fatal("discovery")}
    makeBody:=func(p provider,value string)string{
        raw,_:=json.Marshal(map[string]string{"plugin":p.Plugin,"id":p.ID,"fingerprint":p.Fingerprint,"approval":p.Approval,"value":value})
        return string(raw)
    }
    body:=makeBody(rows[0],"input")
    pluginCall(t,s,token,"POST","capabilities/invoke",body,403)
    a:=pluginAction{Shared:true,Previous:p.Available.Fingerprint,Fingerprint:p.Available.Fingerprint,Permissions:[]string{"item.read"}}
    raw,_:=json.Marshal(a)
    call(t,s,key,"POST",path+"approve",string(raw),200)
    if list(token)=="[]"||list(limited)!="[]"{t.Fatal("delegated permission check")}
    pluginCall(t,s,limited,"POST","capabilities/invoke",body,403)
    pluginCall(t,s,token,"POST","capabilities/result","{}",403)
    pluginCall(t,s,token,"POST","capabilities/invoke",makeBody(rows[0],""),400)
    pluginCall(t,s,token,"POST","capabilities/invoke",strings.Replace(body,rows[0].Approval,"stale",1),409)
    pluginCall(t,s,token,"POST","capabilities/invoke",strings.Replace(body,"{",`{"profile":"hidden",`,1),403)

    // Start an independent SDK client as a managed plugin, then delegate to
    // the real statistics package in the same temporary library.
    file:=pluginFixture(t,s,key)
    script:=`from kollection import Client,log
c=Client()
p,=c.capabilities(id="catalog.search", input="text", output="items")
assert c.call(p,"private-search-input",timeout=8)=={"total":0,"items":[]}
log("delegation-ok")
`
    if e:=os.WriteFile(file,[]byte(script),0600);e!=nil{t.Fatal(e)}
    meta:=`{"id":"sample","name":"Caller","version":"1","permissions":["item.read","capability.read","capability.invoke"]}`
    if e:=os.WriteFile(filepath.Join(filepath.Dir(file),"plugin.json"),[]byte(meta),0600);e!=nil{t.Fatal(e)}
    caller:=candidateFor(t,s,key,"sample")
    opts:=pluginAction{Fingerprint:caller.Available.Fingerprint,Permissions:caller.Available.Permissions}
    call(t,s,key,"POST","plugins/sample/install",actionFor(caller,opts.Permissions...),200)
    l:=s.find("public").app
    l.Lock()
    e:=l.changePlugin(l.sessions[key].db,filepath.Dir(filepath.Dir(file)),srv.URL+"/api/v1",key,"sample","start",opts)
    l.Unlock()
    if e!=nil{t.Fatal(e)}
    waitLog(t,s,key,"delegation-ok")
    var history []task
    saved:=call(t,s,key,"GET","tasks","",200)
    if json.Unmarshal([]byte(saved),&history)!=nil||len(history)!=2{t.Fatal("expected caller and provider tasks")}
    if strings.Contains(saved,"private-search-input"){t.Fatal("stored raw input")}
    // Running tasks sort first. The caller can still be exiting after its
    // success log, so identify the provider by capability, not row position.
    var completed task
    for _,row:=range history{
        if row.Plugin=="library-count"&&row.Capability=="catalog.search"{completed=row}
    }
    if completed.ID==""||completed.Status!="completed"||len(completed.Result)==0{t.Fatal("missing completed provider result",completed.Status)}
    pluginCall(t,s,token,"GET","capabilities/"+completed.ID,"",404)
    call(t,s,key,"GET","capabilities/"+completed.ID,"",200)
    call(t,s,key,"POST","tasks/"+completed.ID+"/retry","{}",409)
    if e=os.WriteFile(filepath.Join(s.root,"plugins","library-count","main.py"),[]byte("print(1)"),0600);e!=nil{t.Fatal(e)}
    if list(token)!="[]"{t.Fatal("modified provider")}
    pluginCall(t,s,token,"POST","capabilities/invoke",body,409)
}

func TestCapabilityCancellation(t *testing.T){
    s,key:=apiTest(t)
    file:=pluginFixture(t,s,key)
    meta:=`{"id":"sample","name":"Sample","version":"1","permissions":["item.read"],"capabilities":[{"id":"test.wait","name":"Wait","input":"none","output":"summary"}]}`
    if e:=os.WriteFile(filepath.Join(filepath.Dir(file),"plugin.json"),[]byte(meta),0600);e!=nil{t.Fatal(e)}
    if e:=os.WriteFile(file,[]byte("import time;time.sleep(60)"),0600);e!=nil{t.Fatal(e)}
    p:=candidateFor(t,s,key,"sample")
    a:=pluginAction{Shared:true,Fingerprint:p.Available.Fingerprint,Permissions:[]string{"item.read"}}
    raw,_:=json.Marshal(a)
    call(t,s,key,"POST","plugins/sample/install",string(raw),200)
    token,id:=grantFor(t,s,key,"item.read","capability.invoke")
    data:=`{"plugin":"sample","id":"test.wait","fingerprint":"`+a.Fingerprint+`","approval":"`+configID(a.Fingerprint,a.Permissions,nil)+`"}`
    answer:=pluginCall(t,s,token,"POST","capabilities/invoke",data,200)
    var taskRef struct{ID string}
    if json.Unmarshal([]byte(answer),&taskRef)!=nil||taskRef.ID==""{t.Fatal("missing task")}
    pluginCall(t,s,token,"POST","capabilities/invoke",data,409)
    l:=s.find("public").app
    l.Lock()
    providerToken:=l.running["sample"].key
    l.Unlock()
    pluginCall(t,s,providerToken,"POST","capabilities/result",`{"value":"`+providerToken+`"}`,400)
    pluginCall(t,s,providerToken,"POST","capabilities/result",`{"value":"`+strings.Repeat("a",33000)+`"}`,400)
    pluginCall(t,s,providerToken,"POST","capabilities/result",`{"value":"pending"}`,200)
    pluginCall(t,s,providerToken,"POST","capabilities/result",`{}`,409)
    if strings.Contains(pluginCall(t,s,token,"GET","capabilities/"+taskRef.ID,"",200),"pending"){t.Fatal("premature result")}
    call(t,s,key,"DELETE","credentials/"+id,"",200)
    status:=call(t,s,key,"GET","capabilities/"+taskRef.ID,"",200)
    if !strings.Contains(status,"cancelled")||strings.Contains(status,"pending"){t.Fatal("orphan task")}
    pluginCall(t,s,providerToken,"GET","items","",403)
}
