package main

import (
 "path/filepath"
 "testing"
)

func TestPortableStorage(t *testing.T){
 base:=t.TempDir()
 exe:=filepath.Join(base,"应用 目录","Kollection.exe")
 got,e:=dataFolder(exe,"")
 if e!=nil||got!=filepath.Join(base,"应用 目录","data"){t.Fatal(got,e)}
 if dir,e:=dataFolder(exe,base);e!=nil||dir!=base{t.Fatal(dir,e)}
 if _,e=dataFolder(exe,"relative");e==nil{t.Fatal("relative override")}
}

func TestBlankTemplateSetup(t *testing.T){
 dir:=t.TempDir()
 l,e:=newLibrary(dir);if e!=nil{t.Fatal(e)}
 db:=l.public
 s,e:=templateState(db,Request{Op:"templateState"})
 if e!=nil||!s.First||len(s.Enabled)+len(s.Custom)!=0{t.Fatal(s,e)}
 extCall(t,l,"",Request{Op:"templateState"},403)
 extCall(t,l,"",Request{Op:"setPreset",Public:true,Key:"unknown",Replace:true},409)
 if _,e=templateState(db,Request{Op:"finishSetup"});e!=nil{t.Fatal(e)}
 db.Close()
 l,e=newLibrary(dir);if e!=nil{t.Fatal(e)}
 db=l.public;defer db.Close()
 s,e=templateState(db,Request{Op:"templateState"})
 if e!=nil||s.First||len(s.Enabled)!=0{t.Fatal(s,e)}
 for _,k:=range []string{"游戏","游戏","笔记"}{
  s,e=templateState(db,Request{Op:"setPreset",Key:k,Replace:true});if e!=nil{t.Fatal(e)}
 }
 if len(s.Enabled)!=2{t.Fatal(s)}
 token,e:=l.unlock("template-setup-fixture",true);if e!=nil{t.Fatal(e)};defer l.lock(token)
 priv,e:=templateState(l.sessions[token].db,Request{Op:"templateState"})
 if e!=nil||len(priv.Enabled)!=0{t.Fatal("cross-library choice",e)}
 s,e=templateState(db,Request{Op:"setPreset",Key:"游戏"});if e!=nil||len(s.Enabled)!=1{t.Fatal(s,e)}
 clone,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer clone.public.Close()
 if e=copyLibrary(db,clone.public);e!=nil{t.Fatal(e)}
 s,e=templateState(clone.public,Request{Op:"templateState"})
 if e!=nil||s.First||len(s.Enabled)!=1||s.Enabled[0]!="笔记"{t.Fatal(s,e)}
}
