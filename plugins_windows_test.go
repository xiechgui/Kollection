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
)

func unpackSample(t *testing.T,s *Shelf,id string){
    t.Helper()
    if e:=os.CopyFS(filepath.Join(s.root,"plugins",id),os.DirFS(filepath.Join("examples",id)));e!=nil{t.Fatal(e)}
}
func TestExternalOnly(t *testing.T){
    s,key:=apiTest(t)
    list:=func()inventory{
        var v inventory
        if e:=json.Unmarshal([]byte(call(t,s,key,"GET","plugins","",200)),&v);e!=nil{t.Fatal(e)}
        return v
    }
    if v:=list();len(v.Packages)!=0||len(v.Issues)!=0{t.Fatal("unexpected default package")}
    // An old sample ID conveys no privileges, required fields or scan behavior.
    id:="image-import"
    dir:=filepath.Join(s.root,"plugins",id)
    if e:=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
    write:=func(name,data string){
        if e:=os.WriteFile(filepath.Join(dir,name),[]byte(data),0600);e!=nil{t.Fatal(e)}
    }
    write("plugin.json",`{"id":"image-import","name":"Other","version":"1","permissions":["item.read"],"tools":["helper.exe"]}`)
    write("main.py","print('example')")
    if len(list().Packages)!=0{t.Fatal("missing tool accepted")}
    write("helper.exe","test data")
    p:=candidateFor(t,s,key,id)
    if p.Available.Name!="Other"||p.Available.FileImport!=nil{t.Fatal("reserved name")}
    a:=actionFor(p,"item.read")
    call(t,s,key,"POST","plugins/"+id+"/install",a,200)
    write("helper.exe","changed")
    call(t,s,key,"POST","plugins/"+id+"/start",a,409)
    if e:=os.Remove(filepath.Join(dir,"main.py"));e!=nil{t.Fatal(e)}
    v:=candidateFor(t,s,key,id)
    if v.Available!=nil||v.Installed==nil{t.Fatal("missing plugin silently replaced")}
    call(t,s,key,"POST","plugins/"+id+"/uninstall",actionFor(v),200)
}
func pluginFixture(t *testing.T,s *Shelf,key string)string{
    t.Helper()
    dir:=filepath.Join(s.root,"plugins","sample")
    if e:=os.MkdirAll(dir,0700);e!=nil{t.Fatal(e)}
    if e:=os.WriteFile(filepath.Join(dir,"plugin.json"),[]byte(`{"id":"sample","name":"Sample","version":"1","permissions":["item.read","item.create"]}`),0600);e!=nil{t.Fatal(e)}
    return filepath.Join(dir,"main.py")
}

func candidateFor(t *testing.T,s *Shelf,key,id string)pluginView{
    t.Helper()
    raw:=call(t,s,key,"GET","plugins","",200)
    var data inventory
    if json.Unmarshal([]byte(raw),&data)!=nil{t.Fatal("invalid inventory")}
    for _,v:=range data.Packages{if v.ID==id{return v}}
    t.Fatal("missing package",id)
    return pluginView{}
}
func actionFor(p pluginView,rights ...string)string{
    a:=pluginAction{Permissions:rights}
    if p.Available!=nil{a.Fingerprint=p.Available.Fingerprint}
    if p.Installed!=nil{a.Previous=p.Installed.Fingerprint}
    raw,_:=json.Marshal(a)
    return string(raw)
}
func TestInstallApprovalIsolation(t *testing.T){
    s,key:=apiTest(t)
    file:=pluginFixture(t,s,key)
    if e:=os.WriteFile(file,[]byte("print('one')"),0600);e!=nil{t.Fatal(e)}
    p:=candidateFor(t,s,key,"sample")
    if p.Installed!=nil||p.Running||p.Available==nil{t.Fatal("auto install")}
    path:="plugins/sample/"
    call(t,s,key,"POST",path+"install",actionFor(p,"item.delete"),400)
    install:=actionFor(p,"item.read")
    call(t,s,key,"POST",path+"install",install,200)
    p=candidateFor(t,s,key,"sample")
    if p.Installed==nil||p.Running{t.Fatal("unexpected start")}
    token,_:=grantFor(t,s,key,"schema.write","item.read")
    pluginCall(t,s,token,"GET","plugins","",403)
    pluginCall(t,s,token,"POST",path+"start",install,403)
    var other Book
    if e:=json.Unmarshal([]byte(call(t,s,"","POST","libraries",`{"name":"other"}`,200)),&other);e!=nil{t.Fatal(e)}
    if candidateFor(t,s,shelfOpen(t,s,other.ID,""),"sample").Installed!=nil{t.Fatal("cross-library installation")}
    if e:=os.WriteFile(file,[]byte("print('edited')"),0600);e!=nil{t.Fatal(e)}
    call(t,s,key,"POST",path+"start",install,409)
    next:=candidateFor(t,s,key,"sample")
    call(t,s,key,"POST",path+"start",actionFor(next,"item.read"),409)
    call(t,s,key,"POST",path+"approve",actionFor(next,"item.read"),200)
    p=candidateFor(t,s,key,"sample")
    call(t,s,key,"POST",path+"uninstall",actionFor(p),200)
    if _,e:=os.Stat(file);e!=nil{t.Fatal("removed source")}
}

func waitLog(t *testing.T,s *Shelf,key,marker string){
    t.Helper()
    deadline:=time.Now().Add(12*time.Second)
    for time.Now().Before(deadline){
        raw:=call(t,s,key,"GET","plugins/sample/logs","",200)
        if strings.Contains(raw,marker){return}
        if strings.Contains(raw,"异常退出"){t.Fatal(raw)}
        time.Sleep(60*time.Millisecond)
    }
    t.Fatal("timeout",call(t,s,key,"GET","plugins/sample/logs","",200))
}
func TestManagedPythonLifecycle(t *testing.T){
    if pythonPath()==""{t.Fatal("Python 3 required on Windows CI")}
    s,key:=apiTest(t)
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    file:=pluginFixture(t,s,key)
    write:=func(marker string){
        script:=`import json,time,urllib.request
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
req=urllib.request.Request(kollection["api"]+"/items",headers={"Authorization":"Bearer "+kollection["token"]})
with opener.open(req,timeout=4) as response:
    assert json.load(response)["total"]==0
print(json.dumps({"message":"`+marker+` "+kollection["token"]}))
time.sleep(60)
`
        if e:=os.WriteFile(file,[]byte(script),0600);e!=nil{t.Fatal(e)}
    }
    write("one")
    l:=s.find("public").app
    op:=func(name string,p pluginView){
        t.Helper()
        l.Lock()
        defer l.Unlock()
        a:=pluginAction{Fingerprint:p.Available.Fingerprint,Permissions:[]string{"item.read"}}
        if p.Installed!=nil{a.Previous=p.Installed.Fingerprint}
        if e:=l.changePlugin(l.sessions[key].db,filepath.Dir(filepath.Dir(file)),srv.URL+"/api/v1",key,"sample",name,a);e!=nil{t.Fatal(name,e)}
    }
    p:=candidateFor(t,s,key,"sample")
    op("install",p);op("start",p)
    waitLog(t,s,key,"one [已隐藏]")
    l.Lock();first:=l.running["sample"].key;l.Unlock()
    write("second")
    p=candidateFor(t,s,key,"sample")
    op("approve",p)
    pluginCall(t,s,first,"GET","items","",403)
    op("start",p)
    waitLog(t,s,key,"second [已隐藏]")
    l.Lock();second:=l.running["sample"].key;l.Unlock()
    op("reload",p)
    pluginCall(t,s,second,"GET","items","",403)
    call(t,s,key,"POST","plugins/sample/stop","{}",200)
    if candidateFor(t,s,key,"sample").Running{t.Fatal("stop")}
    op("start",p)
    call(t,s,key,"POST","lock","",204)
    l.Lock();defer l.Unlock()
    if len(l.leases)+len(l.running)+len(l.logs)!=0{t.Fatal("lock cleanup")}
}

func TestPluginRecordEncryption(t *testing.T){
    s,key:=apiTest(t)
    unpackSample(t,s,"library-count")
    p:=candidateFor(t,s,key,"library-count")
    call(t,s,key,"POST","plugins/library-count/install",actionFor(p,"item.read"),200)
    call(t,s,"","PUT","libraries/public/encryption",`{"password":"sample-passphrase-1234","encrypted":true}`,200)
    key=shelfOpen(t,s,"public","sample-passphrase-1234")
    p=candidateFor(t,s,key,"library-count")
    if p.Installed==nil||p.Running||len(p.Installed.Approved)!=1{t.Fatal("missing approved scopes")}
}

func TestManifestIDSurvivesArchiveFolders(t *testing.T){
    s,key:=apiTest(t)
    file:=pluginFixture(t,s,key)
    if err:=os.WriteFile(file,[]byte("print(1)"),0600);err!=nil{t.Fatal(err)}
    dir:=filepath.Dir(file)
    root:=filepath.Dir(dir)
    p:=candidateFor(t,s,key,"sample")
    a:=actionFor(p,"item.read")
    call(t,s,key,"POST","plugins/sample/install",a,200)
    versionDir:=filepath.Join(root,"Kollection-plugin-sample-v1.0.0-alpha.15-r75.1-win-x64")
    if err:=os.Rename(dir,versionDir);err!=nil{t.Fatal(err)}
    for _,target:=range []string{versionDir,filepath.Join(root,"我的解压目录 (1)","sample")}{
        if target!=versionDir{
            if err:=os.Mkdir(filepath.Dir(target),0700);err!=nil{t.Fatal(err)}
            if err:=os.Rename(versionDir,target);err!=nil{t.Fatal(err)}
        }
        v:=candidateFor(t,s,key,"sample")
        if v.Installed==nil||v.Available==nil||v.Available.Fingerprint!=p.Available.Fingerprint||v.Running{t.Fatal("identity or approval changed")}
        resolved,err:=readPackage(root,"sample")
        if err!=nil||resolved.directory!=target{t.Fatal("launch directory",target,err)}
        if err:=os.WriteFile(filepath.Join(target,"main.py"),[]byte("print(2)"),0600);err!=nil{t.Fatal(err)}
        call(t,s,key,"POST","plugins/sample/start",a,409)
        if err:=os.WriteFile(filepath.Join(target,"main.py"),[]byte("print(1)"),0600);err!=nil{t.Fatal(err)}
    }
}

func TestDuplicatePluginDirectoriesRequireResolution(t *testing.T){
    s,key:=apiTest(t)
    file:=pluginFixture(t,s,key)
    if err:=os.WriteFile(file,[]byte("print(1)"),0600);err!=nil{t.Fatal(err)}
    dir:=filepath.Dir(file)
    root:=filepath.Dir(dir)
    p:=candidateFor(t,s,key,"sample")
    a:=actionFor(p,"item.read")
    call(t,s,key,"POST","plugins/sample/install",a,200)
    if err:=os.CopyFS(filepath.Join(root,"backup"),os.DirFS(dir));err!=nil{t.Fatal(err)}
    var v inventory
    if err:=json.Unmarshal([]byte(call(t,s,key,"GET","plugins","",200)),&v);err!=nil{t.Fatal(err)}
    if len(v.Issues)!=1||!strings.Contains(v.Issues[0],"backup")||len(v.Packages)!=1||
        v.Packages[0].Available!=nil||v.Packages[0].Installed==nil{t.Fatal("ambiguous plugin",v.Issues)}
    if _,err:=readPackage(root,"sample");err==nil{t.Fatal("duplicate bypass")}
    call(t,s,key,"POST","plugins/sample/start",a,409)
}

func TestDiscoveryBoundaries(t *testing.T){
    s,key:=apiTest(t)
    root:=filepath.Join(s.root,"plugins")
    for _,d:=range []string{"empty","bad","wrapper/child/too-deep"}{
        dir:=filepath.Join(root,d)
        if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
        if d=="empty"{continue}
        id:="ok"
        if d=="bad"{id="../not-local"}
        if err:=os.WriteFile(filepath.Join(dir,"plugin.json"),[]byte(`{"id":"`+id+`"}`),0600);err!=nil{t.Fatal(err)}
    }
    var v inventory
    if err:=json.Unmarshal([]byte(call(t,s,key,"GET","plugins","",200)),&v);err!=nil{t.Fatal(err)}
    if len(v.Issues)!=3||len(v.Packages)!=0{t.Fatal(v.Issues)}
    index,err:=discoverPackages(root)
    if err!=nil||len(index.paths)!=0{t.Fatal("invalid ID or excessive nesting",err)}
}
