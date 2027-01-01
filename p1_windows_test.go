package main

import (
    "encoding/json"
    "os"
    "path/filepath"
    "testing"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

func p1JSON(t *testing.T, v any) string {
    t.Helper()
    raw,err:=json.Marshal(v)
    if err!=nil{t.Fatal(err)}
    return string(raw)
}

// Use external packages and a real temporary shelf, never a user library.
func indexFixture(t *testing.T,s *Shelf,key,id,tag,field,media string)pluginAction{
    t.Helper()
    dir:=filepath.Join(s.root,"plugins",id)
    if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
    save:=func(name string,data []byte){
        if err:=os.WriteFile(filepath.Join(dir,name),data,0600);err!=nil{t.Fatal(err)}
    }
    file:=bindingSpec{Key:"file",Label:"文件",Fields:[]fieldSpec{
        {Key:"filename",Label:"文件名",Required:true,Kind:"text",Mode:"single"},
    }}
    m:=manifest{ID:id,Name:id,Version:"1",Permissions:[]string{"item.read"},
        FileImport:&importSpec{Kind:"index"},Bindings:[]bindingSpec{file}}
    a:=pluginAction{Permissions:m.Permissions,Mapping:mapping{
        "file":{Tag:tag,Fields:map[string]string{"filename":field}},
    }}
    if media==""{
        data,err:=os.ReadFile(filepath.Join("examples","file-index","settings.json"))
        if err!=nil{t.Fatal(err)}
        save("settings.json",data)
        a.AutoStart=true
    }else{
        m.FileImport.Kind="media"
        m.Bindings=append(m.Bindings,bindingSpec{Key:"media",Label:"媒体",Fields:[]fieldSpec{}})
        a.Mapping["media"]=binding{Tag:media,Fields:map[string]string{}}
    }
    save("plugin.json",[]byte(p1JSON(t,m)))
    save("main.py",[]byte("import time\ntime.sleep(45)"))
    a.Fingerprint=candidateFor(t,s,key,id).Available.Fingerprint
    call(t,s,key,"POST","plugins/"+id+"/install",p1JSON(t,a),200)
    return a
}

func TestRetryStartupSnapshot(t *testing.T){
    s,key:=apiTest(t)
    ids:=mappingFixture(t,s,key,"books")
    a:=indexFixture(t,s,key,"idx",ids["work"],ids["text"],"")
    profile:=map[string]any{"op":"save","name":"first","fingerprint":a.Fingerprint,
        "values":map[string]any{"path":t.TempDir(),"startup":true}}
    save:=func() {
        var result struct{ID string; Revision int}
        raw:=call(t,s,key,"POST","plugins/idx/profiles",p1JSON(t,profile),200)
        if e:=json.Unmarshal([]byte(raw),&result);e!=nil{t.Fatal(e)}
        profile["id"],profile["revision"]=result.ID,result.Revision
    }
    save()
    a.Plan=true
    call(t,s,key,"POST","plugins/idx/start",p1JSON(t,a),200)
    var list []task
    if e:=json.Unmarshal([]byte(call(t,s,key,"GET","tasks","",200)),&list);e!=nil||len(list)!=1{t.Fatal(e,list)}
    path:="tasks/"+list[0].ID+"/"
    call(t,s,key,"POST",path+"cancel","{}",200)
    var retry task
    if e:=json.Unmarshal([]byte(call(t,s,key,"POST",path+"retry","{}",200)),&retry);e!=nil{t.Fatal(e)}
    call(t,s,key,"POST","tasks/"+retry.ID+"/cancel","{}",200)
    profile["values"]=map[string]any{"path":t.TempDir(),"startup":true}
    save()
    call(t,s,key,"POST",path+"retry","{}",409)
    profile["op"]="delete"
    call(t,s,key,"POST","plugins/idx/profiles",p1JSON(t,profile),200)
    call(t,s,key,"POST",path+"retry","{}",409)
    call(t,s,key,"GET","schema","",200)
    call(t,s,key,"POST","plugins/idx/start",p1JSON(t,a),200)
    if candidateFor(t,s,key,"idx").Running{t.Fatal("empty plan started")}
}

func TestSharedFileRepair(t *testing.T){
    s,key:=apiTest(t)
    ids:=mappingFixture(t,s,key,"books")
    exec:=func(rev int,ops []map[string]any)c.Receipt{
        var r c.Receipt
        body:=map[string]any{"revision":rev,"atomic":true,"operations":ops}
        if err:=json.Unmarshal([]byte(call(t,s,key,"POST","commands",p1JSON(t,body),200)),&r);err!=nil{t.Fatal(err)}
        return r
    }
    tag:=exec(1,[]map[string]any{{"op":"tag.create","tag":map[string]string{"name":"视频","parent":ids["work"]}}}).Results[0].ID
    a:=indexFixture(t,s,key,"idx",ids["work"],ids["text"],"")
    indexFixture(t,s,key,"picture",ids["work"],ids["text"],ids["book"])
    indexFixture(t,s,key,"video",ids["work"],ids["text"],tag)
    replacement:=exec(2,[]map[string]any{
        {"op":"property.delete","id":ids["text"]},
        {"op":"property.create","property":map[string]string{"name":"新文件名","owner":ids["work"],"kind":"text","mode":"single"}},
    }).Results[1].ID
    a.Previous=a.Fingerprint
    a.Mapping["file"].Fields["filename"]=replacement
    a.Repair=[]string{"picture","missing"}
    call(t,s,key,"POST","plugins/idx/approve",p1JSON(t,a),409)
    if !candidateFor(t,s,key,"picture").Installed.NeedsMapping{t.Fatal("partial repair")}
    a.Repair=[]string{"picture","video"}
    call(t,s,key,"POST","plugins/idx/approve",p1JSON(t,a),200)
    for _,id:=range []string{"picture","video","idx"}{
        p:=candidateFor(t,s,key,id).Installed
        if p.NeedsMapping||p.Mapping["file"].Fields["filename"]!=replacement{t.Fatal(id)}
    }
    a.Repair=nil
    a.Mapping["file"].Fields["filename"]=ids["other"]
    call(t,s,key,"POST","plugins/idx/approve",p1JSON(t,a),409)
}
