package main

import (
 "testing"
 "encoding/json"
)

func TestTemplates(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 b:=Blueprint{Presentation:Presentation{Name:"Album",Layout:"图集",Roles:[]string{"摄影"}},Tags:"资料/图片",Fields:[]Field{{Name:"时间",Kind:"日期"}}}
 a:=Request{Op:"saveTemplate",Template:&b}
 if _,e=templateAction(db,a);e!=nil{t.Fatal(e)}
 stale:=b
 if e=save(db,Item{Title:"Photo",Display:&b.Presentation});e!=nil{t.Fatal(e)}
 b.Name="New"
 if _,e=templateAction(db,a);e!=nil{t.Fatal(e)}
 if _,e=templateAction(db,Request{Op:"removeTemplate",Template:&stale});e==nil{t.Fatal("stale template")}
 clone,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer clone.public.Close()
 if e=copyLibrary(db,clone.public);e!=nil{t.Fatal(e)}
 data,e:=templateAction(clone.public,Request{Op:"templates"});if e!=nil{t.Fatal(e)}
 raw,_:=json.Marshal(data)
 if len(data.([]Blueprint))!=1||data.([]Blueprint)[0].Name!="New"{t.Fatal(string(raw))}
 a.Op="removeTemplate"
 if _,e=templateAction(db,a);e!=nil{t.Fatal(e)}
 out:=Result{}
 if e=collect(db,false,Request{},&out);e!=nil||len(out.Items)!=1||out.Items[0].Display==nil||out.Items[0].Display.Name!="Album"{t.Fatal("display snapshot",e)}
}
