package main

import (
    "encoding/json"
    "fmt"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "strings"
    "testing"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

func mappingFixture(t *testing.T,s *Shelf,owner,label string)map[string]string{
    t.Helper()
    raw:=call(t,s,owner,"POST","commands",fmt.Sprintf(`{
       "atomic":true,"revision":0,"operations":[
         {"op":"tag.create","as":"work","tag":{"name":"作品"}},
         {"op":"tag.create","as":"book","tag":{"name":%q,"parent":"$work"}},
         {"op":"tag.create","as":"person","tag":{"name":"人物"}},
         {"op":"property.create","as":"text","property":{"name":"出版单位","owner":"$work","kind":"text","mode":"single"}},
         {"op":"property.create","as":"other","property":{"name":"出版单位","owner":"$person","kind":"text","mode":"single"}},
         {"op":"property.create","as":"release","property":{"name":"初版","owner":"$book","kind":"date","mode":"single"}},
         {"op":"property.create","as":"people","property":{"name":"作者","owner":"$book","kind":"reference","mode":"list","target":"$person","extras":["角色"]}},
         {"op":"property.create","as":"tags","property":{"name":"别名","owner":"$book","kind":"text","mode":"set"}}
       ]}`,label),200)
    var receipt c.Receipt
    if e:=json.Unmarshal([]byte(raw),&receipt);e!=nil{t.Fatal(e)}
    ids:=map[string]string{}
    for _,v:=range receipt.Results{ids[v.Alias]=v.ID}
    return ids
}
func mappedAction(p pluginView,m mapping)string{
    a:=pluginAction{Fingerprint:p.Available.Fingerprint,Permissions:p.Available.Permissions,Mapping:m}
    if p.Installed!=nil{a.Previous=p.Installed.Fingerprint}
    b,_:=json.Marshal(a)
    return string(b)
}

func TestManifestRequiresFieldArray(t *testing.T){
    if validSpecs([]bindingSpec{{Key:"record",Label:"记录"}}){t.Fatal("missing fields must not reach the mapping form")}
    if !validSpecs([]bindingSpec{{Key:"record",Label:"记录",Fields:[]fieldSpec{}}}){t.Fatal("tag-only group rejected")}
}

func TestMappingGuardsAndRecovery(t *testing.T){
    s,key:=apiTest(t)
    ids:=mappingFixture(t,s,key,"图书")
    unpackSample(t,s,"field-check")
    p:=candidateFor(t,s,key,"field-check")
    prefix:="plugins/field-check/"
    fields:=map[string]string{}
    m:=mapping{"record":{Tag:ids["book"],Fields:fields}}
    for _,bad:=range []string{"",ids["other"],ids["release"],ids["tags"],"unknown"}{
        fields["description"]=bad
        call(t,s,key,"POST",prefix+"install",mappedAction(p,m),409)
    }
    fields["description"]=ids["text"]
    fields["extra"]="unknown"
    call(t,s,key,"POST",prefix+"install",mappedAction(p,m),409)
    delete(fields,"extra")
    fields["released"]=ids["release"]
    call(t,s,key,"POST",prefix+"install",mappedAction(p,m),200)
    call(t,s,key,"PATCH","properties/"+ids["text"],`{"name":"出版社"}`,200,"1")
    call(t,s,key,"PATCH","tags/"+ids["book"],`{"name":"新书"}`,200,"2")
    call(t,s,"","PUT","libraries/public/encryption",`{"password":"sample-passphrase-1234","encrypted":true}`,200)
    key=shelfOpen(t,s,"public","sample-passphrase-1234")
    p=candidateFor(t,s,key,"field-check")
    if p.Installed==nil||p.Installed.NeedsMapping||!sameMapping(m,p.Installed.Mapping){t.Fatal("rename or encryption broke mapping")}
    call(t,s,key,"DELETE","properties/"+ids["release"],"",200,"3")
    p=candidateFor(t,s,key,"field-check")
    if !p.Installed.NeedsMapping{t.Fatal("stale field accepted")}
    call(t,s,key,"POST",prefix+"start",mappedAction(p,m),409)
    delete(fields,"released")
    call(t,s,key,"POST",prefix+"approve",mappedAction(p,m),200)
    if candidateFor(t,s,key,"field-check").Installed.NeedsMapping{t.Fatal("repair failed")}
    call(t,s,key,"POST",prefix+"uninstall",mappedAction(p,m),200)
    var n int
    if e:=s.find("public").app.sessions[key].db.QueryRow("SELECT count(*) FROM plugin_mappings").Scan(&n);e!=nil||n!=0{t.Fatal("orphan mapping")}
}

func TestMappedSDKAcrossLibraries(t *testing.T){
    s,key:=apiTest(t)
    file:=pluginFixture(t,s,key)
    manifest:=`{"id":"sample","name":"试验","version":"1","permissions":["item.read","item.create","item.update"],
      "bindings":[{"key":"record","label":"记录","fields":[
        {"key":"name","label":"来源","kind":"text","mode":"single","required":true},
        {"key":"variants","label":"别名","kind":"text","mode":"set"},
        {"key":"when","label":"日期","kind":"date","mode":"single"},
        {"key":"people","label":"作者","kind":"reference","mode":"list","target":"person"}
      ]},{"key":"person","label":"作者","fields":[]}]}`
    if e:=os.WriteFile(filepath.Join(filepath.Dir(file),"plugin.json"),[]byte(manifest),0600);e!=nil{t.Fatal(e)}
    source:=`from kollection import Client, Reference, log, MappingError
from datetime import date
import time
client = Client()
record = client.binding("record")
person = client.binding("person")
assert not record.has("unknown")
try:
    record.values({"unknown": 1})
except MappingError:
    pass
else:
    raise AssertionError()
author = person.create("青川")
credit = Reference(author["id"], ["编者"])
created = record.create("初版", name="示例", variants=["甲","乙"], when=date(2026,12,1), people=[credit])
item = next(record.items())
assert record.read(item,"name")=="示例"
assert record.read(item,"people")==[credit]
assert record.read(item,"when")==date(2026,12,1)
assert record.read(item,"variants")==["甲","乙"]
record.update(item, name="修订", when=None)
updated = client.get(created["id"])
assert record.read(updated,"when") is None
assert record.read(updated,"name")=="修订"
log("mapped SDK ready")
time.sleep(60)
`
    if e:=os.WriteFile(file,[]byte(source),0600);e!=nil{t.Fatal(e)}
    var other Book
    if e:=json.Unmarshal([]byte(call(t,s,"","POST","libraries",`{"name":"B"}`,200)),&other);e!=nil{t.Fatal(e)}
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    var previous mapping
    for n,id:=range []string{"public",other.ID}{
        if n>0{key=shelfOpen(t,s,id,"")}
        ids:=mappingFixture(t,s,key,[]string{"书籍","文集"}[n])
        p:=candidateFor(t,s,key,"sample")
        if previous!=nil{call(t,s,key,"POST","plugins/sample/install",mappedAction(p,previous),409)}
        m:=mapping{
            "record":{Tag:ids["book"],Fields:map[string]string{"name":ids["text"],"when":ids["release"],"variants":ids["tags"],"people":ids["people"]}},
            "person":{Tag:ids["work"]},
        }
        call(t,s,key,"POST","plugins/sample/install",mappedAction(p,m),409)
        m["person"]=binding{Tag:ids["person"]}
        call(t,s,key,"POST","plugins/sample/install",mappedAction(p,m),200)
        l:=s.find(id).app
        l.Lock()
        e:=l.changePlugin(l.sessions[key].db,filepath.Dir(filepath.Dir(file)),srv.URL+"/api/v1",key,"sample","start",
            pluginAction{Fingerprint:p.Available.Fingerprint,Permissions:p.Available.Permissions,Mapping:m})
        l.Unlock()
        if e!=nil{t.Fatal(e)}
        waitLog(t,s,key,"mapped SDK ready")
        if !strings.Contains(call(t,s,key,"GET","items","",200),ids["text"]){t.Fatal("wrong property")}
        call(t,s,key,"DELETE","properties/"+ids["text"],"",200,"4")
        current:=candidateFor(t,s,key,"sample")
        if current.Running||!current.Installed.NeedsMapping{t.Fatal("stale mapping still running")}
        previous=m
    }
}
