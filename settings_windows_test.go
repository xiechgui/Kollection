package main

import (
    "encoding/json"
    "testing"
    "os"
    "strings"
    "path/filepath"
    "net/http/httptest"
    "net/http"
    cfg "github.com/xiechgui/Kollection/internal/settings"
)

func TestLayers(t *testing.T) {
    min:=1
    field:=cfg.Field{Key:"limit",Label:"Limit",Type:"integer",Min:&min,Default:json.Number("1")}
    def:=cfg.Definition{Version:1,Groups:[]cfg.Group{{Name:"Options",Fields:[]cfg.Field{
        field,{Key:"watch",Label:"Watch",Type:"boolean",Default:true},
        {Key:"key",Label:"Key",Type:"password",Required:true},
        {Key:"mode",Label:"Mode",Type:"enum",Options:[]string{"all","new"},Default:"new"},
    }}}}
    fields,e:=def.Compile()
    if e!=nil {t.Fatal(e)}
    secret:=map[string]string{"key":"demo"}
    layers:=[]cfg.Values{{"limit":json.Number("2")},{"limit":json.Number("3")},{"limit":json.Number("4"),"watch":false}}
    for i,n:=range []string{"1","2","3","4"} {
        out,e:=fields.Resolve(secret,layers[:i]...)
        if e!=nil || out["limit"]!=json.Number(n) || out["watch"]!=(i<3) || out["key"]!="demo" {t.Fatal(i)}
    }
    if _,e:=fields.Resolve(nil); e==nil {t.Fatal("missing required secret")}
    for _,bad:=range []cfg.Values{{"watch":0},{"limit":json.Number("0")},{"limit":json.Number("1.5")},{"mode":"other"},{"key":"override"},{"extra":true}} {
        if _,e:=fields.Resolve(secret,bad); e==nil {t.Fatal("invalid override")}
    }
    def.Groups[0].Fields=append(def.Groups[0].Fields,field)
    if _,e:=def.Compile();e==nil {t.Fatal("duplicate key")}
    def.Groups[0].Fields=[]cfg.Field{{Key:"key",Label:"Key",Type:"password",Default:"demo"}}
    if _,e:=def.Compile();e==nil {t.Fatal("password default")}
}

func TestPluginProfiles(t *testing.T){
    s,key:=apiTest(t)
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    file:=pluginFixture(t,s,key)
    script:=`import time
from kollection import Client,log
c=Client()
v=c.settings()
assert v["size"]==7 and v["key"]=="fixture-only"
v["size"]=1
assert c.settings()["size"]==7
c.progress(message="progress "+v["key"])
log("verified "+v["key"])
time.sleep(25)
`
    if e:=os.WriteFile(file,[]byte(script),0600);e!=nil{t.Fatal(e)}
    schema:=`{"version":1,"groups":[{"name":"Options","fields":[
        {"key":"size","type":"integer","label":"Size","default":1,"min":1},
        {"key":"key","type":"password","label":"Secret"}]}]}`
    path:=filepath.Join(filepath.Dir(file),"settings.json")
    if e:=os.WriteFile(path,[]byte(schema),0600);e!=nil{t.Fatal(e)}
    p:=candidateFor(t,s,key,"sample")
    prefix:="plugins/sample/"
    install:=actionFor(p,"item.read")
    call(t,s,key,"POST",prefix+"install",install,200)
    token,_:=grantFor(t,s,key,"item.read")
    pluginCall(t,s,token,"GET",prefix+"profiles","",403)
    pluginCall(t,s,token,"POST",prefix+"profiles","{}",403)
    save:=func(body string,status int)string{
        return call(t,s,key,"POST",prefix+"profiles",`{"fingerprint":"`+p.Available.Fingerprint+`",`+body+`}`,status)
    }
    save(`"op":"save","name":"Test","values":{"size":false}`,400)
    raw:=save(`"op":"save","name":"Test","values":{"size":2,"key":"fixture-only"}`,200)
    var saved profileView
    if json.Unmarshal([]byte(raw),&saved)!=nil||saved.ID==""||saved.Revision!=1{t.Fatal("save")}
    save(`"op":"save","name":"test"`,409)
    check:=func(){
        data:=call(t,s,key,"GET",prefix+"profiles","",200)
        if strings.Contains(data,"fixture-only")||strings.Contains(data,"protected")||!strings.Contains(data,`"configured":["key"]`){t.Fatal("redaction")}
    }
    check()
    var other Book
    if e:=json.Unmarshal([]byte(call(t,s,"","POST","libraries",`{"name":"other"}`,200)),&other);e!=nil{t.Fatal(e)}
    otherKey:=shelfOpen(t,s,other.ID,"")
    call(t,s,otherKey,"POST",prefix+"install",install,200)
    if strings.TrimSpace(call(t,s,otherKey,"GET",prefix+"profiles","",200))!="[]"{t.Fatal("profile leaked across libraries")}
    call(t,s,"","PUT","libraries/public/encryption",`{"password":"sample-passphrase-1234","encrypted":true}`,200)
    key=shelfOpen(t,s,"public","sample-passphrase-1234")
    check()
    l:=s.find("public").app
    db:=l.sessions[key].db
    var data string
    if e:=db.QueryRow("SELECT data FROM plugin_profiles WHERE id=?",saved.ID).Scan(&data);e!=nil||strings.Contains(data,"fixture-only"){t.Fatal("plaintext credential")}
    a:=pluginAction{Fingerprint:p.Available.Fingerprint,Permissions:[]string{"item.read"},
        launchOptions:launchOptions{Profile:saved.ID,Revision:1,Step:cfg.Values{"size":json.Number("4")},Overrides:cfg.Values{"size":json.Number("7")}}}
    l.Lock()
    e:=l.changePlugin(db,filepath.Dir(filepath.Dir(file)),srv.URL+"/api/v1",key,"sample","start",a)
    l.Unlock()
    if e!=nil{t.Fatal(e)}
    waitLog(t,s,key,"verified")
    call(t,s,key,"POST",prefix+"stop","{}",200)
    logs:=call(t,s,key,"GET",prefix+"logs","",200)
    tasks:=call(t,s,key,"GET","tasks","",200)
    var history []task
    if json.Unmarshal([]byte(tasks),&history)!=nil||len(history)!=1||history[0].Profile!=saved.ID||
        !strings.Contains(tasks,"progress [已隐藏]")||strings.Contains(logs+tasks,"fixture-only"){t.Fatal("unsafe task or log")}
    update:=`"op":"save","name":"Renamed","id":"`+saved.ID+`","revision":1,"values":{"size":3}`
    save(update,200)
    check()
    save(update,409)
    call(t,s,key,"POST","tasks/"+history[0].ID+"/retry","{}",409)
    save(`"op":"save","name":"Reset","id":"`+saved.ID+`","revision":2,"values":{"key":null}`,200)
    if strings.Contains(call(t,s,key,"GET",prefix+"profiles","",200),`"configured":["key"]`){t.Fatal("clear")}
    save(`"op":"delete","id":"`+saved.ID+`","revision":3`,200)
    if e:=os.WriteFile(path,[]byte(schema+" "),0600);e!=nil{t.Fatal(e)}
    call(t,s,key,"POST",prefix+"start",install,409)
    if e:=os.WriteFile(path,[]byte("{}"),0600);e!=nil{t.Fatal(e)}
    if candidateFor(t,s,key,"sample").Available!=nil{t.Fatal("bad schema")}
}
