package main

import (
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "strings"
    "testing"
    "time"

    wf "github.com/xiechgui/Kollection/internal/workflow"
)

func TestWorkflowExpressions(t *testing.T){
    results:=wf.Results{"first":{"count":json.Number("2"),"items":[]any{map[string]any{"name":"demo"}}}}
    in:=wf.Input{Source:"first",Field:"items.0.name"}
    if v,ok:=results.Resolve(in,"");!ok||v!="demo"{t.Fatal("array field")}
    n:=wf.Node{Key:"second",Input:in,When:&wf.Condition{Source:"first",Field:"count",Op:"gt",Value:"1"}}
    if !results.Matches(n.When)||!n.Valid(map[string]bool{"first":true})||n.Valid(nil){t.Fatal("condition")}
    n.When.Value="3"
    if results.Matches(n.When){t.Fatal("comparison")}
    n.When.Op="missing"
    n.When.Field="items.99.name"
    if !results.Matches(n.When){t.Fatal("missing")}
    n.Input.Field="items..name"
    if n.Valid(map[string]bool{"first":true}){t.Fatal("invalid path accepted")}
}

func TestWorkflowExecution(t *testing.T){
    s,key:=apiTest(t)
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    file:=pluginFixture(t,s,key)
    meta:=`{"id":"sample","name":"Demo","version":"1","permissions":["item.read"],"capabilities":[{"id":"demo.echo","name":"Echo","input":"text","output":"summary"}]}`
    if e:=os.WriteFile(filepath.Join(filepath.Dir(file),"plugin.json"),[]byte(meta),0600);e!=nil{t.Fatal(e)}
    script:=`import time
from kollection import Client
client=Client()
value=client.invocation()["value"]
time.sleep(.3)
client.respond({"answer":"one" if value=="private-run-value" else "two" if value=="one" else "other"})
`
    if e:=os.WriteFile(file,[]byte(script),0600);e!=nil{t.Fatal(e)}
    p:=candidateFor(t,s,key,"sample")
    call(t,s,key,"POST","plugins/sample/install",actionFor(p,"item.read"),200)
    token,_:=grantFor(t,s,key,"item.read","capability.invoke")
    pluginCall(t,s,token,"GET","workflows","",403)
    pluginCall(t,s,token,"POST","workflows","{}",403)
    step:=flowStep{Plugin:"sample",Capability:"demo.echo",Fingerprint:p.Available.Fingerprint,
        Approval:configID(p.Available.Fingerprint,[]string{"item.read"},nil),
        Node:wf.Node{Key:"first",Input:wf.Input{Source:"run"}}}
    last:=step
    last.Key="last"
    last.Input=wf.Input{Source:"first",Field:"answer"}
    last.When=&wf.Condition{Source:"first",Field:"answer",Op:"eq",Value:"one"}
    last.Confirm=true
    plan:=workflow{Name:"Demo",Steps:[]flowStep{last,step}}
    save:=func(status int)string{
        b,_:=json.Marshal(plan)
        return call(t,s,key,"POST","workflows",string(b),status)
    }
    save(400)
    plan.Steps=[]flowStep{step,last}
    var saved workflow
    if json.Unmarshal([]byte(save(200)),&saved)!=nil||saved.Revision!=1||saved.ID==""{t.Fatal("save")}
    plan=saved
    if json.Unmarshal([]byte(save(200)),&saved)!=nil||saved.Revision!=2{t.Fatal("edit")}
    save(409)
    prefix:="workflows/"+saved.ID+"/"
    call(t,s,key,"POST",prefix+"run",`{"revision":1}`,409)
    call(t,s,"","PUT","libraries/public/encryption",`{"password":"sample-passphrase-1234","encrypted":true}`,200)
    key=shelfOpen(t,s,"public","sample-passphrase-1234")
    if !strings.Contains(call(t,s,key,"GET","workflows","",200),saved.ID){t.Fatal("transfer")}
    var other Book
    if e:=json.Unmarshal([]byte(call(t,s,"","POST","libraries",`{"name":"other"}`,200)),&other);e!=nil{t.Fatal(e)}
    if strings.TrimSpace(call(t,s,shelfOpen(t,s,other.ID,""),"GET","workflows","",200))!="[]"{t.Fatal("isolation")}
    start:=func(value string)string{
        t.Helper()
        r:=httptest.NewRequest("POST",srv.URL+"/api/v1/"+prefix+"run",strings.NewReader(`{"revision":2,"value":"`+value+`"}`))
        r.Header.Set("Content-Type","application/json")
        r.Header.Set("X-Session",key)
        w:=httptest.NewRecorder()
        s.v1(w,r)
        var row task
        if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&row)!=nil||row.ID==""||row.Status!="running"{t.Fatal("start",w.Code,w.Body.String())}
        return row.ID
    }
    wait:=func(id,status string)task{
        t.Helper()
        for end:=time.Now().Add(12*time.Second);time.Now().Before(end);time.Sleep(50*time.Millisecond){
            raw:=call(t,s,key,"GET","tasks","",200)
            if strings.Contains(raw,"private-run-value"){t.Fatal("input persisted")}
            var rows []task
            if json.Unmarshal([]byte(raw),&rows)!=nil{t.Fatal("history")}
            for _,row:=range rows{
                if row.ID!=id{continue}
                if row.Status==status{return row}
                if row.Status=="failed"{t.Fatal(row.Message)}
            }
        }
        t.Fatal("timeout",status)
        return task{}
    }
    id:=start("private-run-value")
    ops:="tasks/"+id+"/"
    call(t,s,key,"POST",ops+"pause","{}",200)
    wait(id,"paused")
    call(t,s,key,"POST",ops+"resume","{}",200)
    wait(id,"review")
    call(t,s,key,"POST",prefix+"run",`{"revision":2,"value":"again"}`,409)
    call(t,s,key,"POST",ops+"confirm","{}",200)
    done:=wait(id,"completed")
    if done.Done!=2||len(done.Trace)!=2{t.Fatal("trace")}
    if !strings.Contains(string(wait(done.Trace[1].Task,"completed").Result),"two"){t.Fatal("binding")}
    if wait(start("other"),"completed").Trace[1].Status!="skipped"{t.Fatal("skip")}
    id=start("private-run-value")
    call(t,s,key,"POST","tasks/"+id+"/cancel","{}",200)
    wait(id,"cancelled")
    id=start("private-run-value")
    wait(id,"review")
    call(t,s,key,"POST","lock","{}",204)
    key=shelfOpen(t,s,"public","sample-passphrase-1234")
    wait(id,"cancelled")
    if e:=os.WriteFile(file,[]byte("print(1)"),0600);e!=nil{t.Fatal(e)}
    call(t,s,key,"POST",prefix+"run",`{"revision":2,"value":"again"}`,409)
    call(t,s,key,"POST",prefix+"delete",`{"revision":2}`,200)
}
