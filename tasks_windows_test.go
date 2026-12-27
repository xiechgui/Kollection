package main

import (
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "testing"
    "time"
)

func TestTaskLifecycle(t *testing.T){
    s,key:=apiTest(t)
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    file:=pluginFixture(t,s,key)
    script:=`import time
from kollection import Client
c=Client()
while True:
    c.progress(3, 10, "working")
    time.sleep(.08)
`
    save:=func(code string){if e:=os.WriteFile(file,[]byte(code),0600);e!=nil{t.Fatal(e)}}
    save(script)
    l:=s.find("public").app
    p:=candidateFor(t,s,key,"sample")
    call(t,s,key,"POST","plugins/sample/install",actionFor(p,"item.read"),200)
    start:=func(){
        t.Helper()
        l.Lock()
        defer l.Unlock()
        e:=l.changePlugin(l.sessions[key].db,filepath.Dir(filepath.Dir(file)),srv.URL+"/api/v1",key,"sample","start",pluginAction{Fingerprint:p.Available.Fingerprint,Permissions:[]string{"item.read"}})
        if e!=nil{t.Fatal(e)}
    }
    wait:=func(status string)task{
        t.Helper()
        var rows []task
        for end:=time.Now().Add(10*time.Second);time.Now().Before(end);time.Sleep(70*time.Millisecond){
            if json.Unmarshal([]byte(call(t,s,key,"GET","tasks","",200)),&rows)!=nil{t.Fatal("snapshot")}
            if len(rows)>0&&rows[0].Status==status&&(status!="running"||rows[0].Done==3){return rows[0]}
        }
        t.Fatal(status,rows)
        return task{}
    }
    start()
    first:=wait("running")
    prefix:="tasks/"+first.ID+"/"
    l.Lock();token:=l.running["sample"].key;l.Unlock()
    pluginCall(t,s,token,"GET","tasks","",403)
    pluginCall(t,s,token,"POST",prefix+"cancel","{}",403)
    pluginCall(t,s,token,"POST","tasks/progress",`{"done":12,"total":10}`,400)
    call(t,s,key,"POST",prefix+"pause","{}",200)
    wait("paused")
    call(t,s,key,"POST",prefix+"resume","{}",200)
    wait("running")
    call(t,s,key,"POST",prefix+"cancel","{}",200)
    wait("cancelled")
    pluginCall(t,s,token,"GET","items","",403)
    save("raise ValueError('failure')")
    call(t,s,key,"POST",prefix+"retry","{}",409)
    p=candidateFor(t,s,key,"sample")
    call(t,s,key,"POST","plugins/sample/approve",actionFor(p,"item.read"),200)
    start()
    bad:=wait("failed")
    var retry task
    if json.Unmarshal([]byte(call(t,s,key,"POST","tasks/"+bad.ID+"/retry","{}",200)),&retry)!=nil||
        retry.ID==bad.ID||retry.RetryOf!=bad.ID{t.Fatal("retry identity")}
    wait("failed")
    call(t,s,key,"POST","lock","{}",204)
    key=shelfOpen(t,s,"public","")
    if wait("failed").ID!=retry.ID{t.Fatal("missing history")}
}
