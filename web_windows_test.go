package main

import (
    "io/fs"
    "net/http/httptest"
    "os"
    "path/filepath"
    "testing"
    "testing/fstest"
)

func TestWebBootstrapAndOverrides(t *testing.T){
    parent:=t.TempDir()
    exe:=filepath.Join(parent,"Kollection-version.exe")
    assets:=fstest.MapFS{
        "index.html":&fstest.MapFile{Data:[]byte("original")},
        "assets/app.js":&fstest.MapFile{Data:[]byte("javascript")},
    }
    ui,e:=openWeb(exe,assets)
    if e!=nil{t.Fatal(e)}
    defer ui.Close()
    check:=func(url string,code int,body string){
        t.Helper()
        w:=httptest.NewRecorder()
        ui.ServeHTTP(w,httptest.NewRequest("GET",url,nil))
        if w.Code!=code||code==200&&w.Body.String()!=body{t.Fatal(url,w.Code,w.Body.String())}
    }
    check("/",200,"original")
    check("/assets/app.js",200,"javascript")
    dir:=filepath.Join(parent,"web")
    write:=func(name,body string){
        if e:=os.WriteFile(filepath.Join(dir,name),[]byte(body),0600);e!=nil{t.Fatal(e)}
    }
    write("index.html","edited")
    write("mine.txt","extra")
    check("/",200,"edited")
    check("/mine.txt",200,"extra")
    check("/assets/",404,"")
    check("/../outside",404,"")
    check("/..%5Coutside",404,"")
    if e=os.Remove(filepath.Join(dir,"assets","app.js"));e!=nil{t.Fatal(e)}
    ui.Close()
    ui,e=openWeb(exe,assets)
    if e!=nil{t.Fatal(e)}
    defer ui.Close()
    check("/",200,"edited")
    check("/assets/app.js",404,"")
    check("/mine.txt",200,"extra")
    ui.Close()
    if e=os.Rename(dir,dir+"-backup");e!=nil{t.Fatal(e)}
    if e=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
    ui,e=openWeb(exe,assets)
    if e!=nil{t.Fatal(e)}
    check("/",404,"")
    ui.Close()
    if e=os.Remove(dir);e!=nil{t.Fatal("existing empty directory was changed",e)}
    ui,e=openWeb(exe,assets)
    if e!=nil{t.Fatal(e)}
    defer ui.Close()
    check("/",200,"original")
}

func TestFailedWebExtractionLeavesNoPartialInstall(t *testing.T){
    dir:=t.TempDir()
    broken:=fstest.MapFS{"a":&fstest.MapFile{Data:[]byte("first")},"z":&fstest.MapFile{Mode:fs.ModeSymlink}}
    if _,e:=openWeb(filepath.Join(dir,"app.exe"),broken);e==nil{t.Fatal("expected copy failure")}
    files,e:=os.ReadDir(dir)
    if e!=nil||len(files)!=0{t.Fatal("incomplete installation",files,e)}
}
