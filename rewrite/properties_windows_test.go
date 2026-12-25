package main

import "testing"

func TestPersonalFields(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
 must(save(db,Item{Title:"Example",Tags:"笔记"}))
 pref:=Request{Focus:1,Kind:"watch",Item:Item{Rev:1,Profile:Personal{Favorite:true,Rating:4}}}
 must(saveProfile(db,pref))
 if saveProfile(db,pref)==nil{t.Fatal("stale write")}
 var out Result
 must(collect(db,false,Request{Criteria:Criteria{Exact:true,FieldName:"个人评分",FieldValue:"4",Favorite:true}},&out))
 if out.Total!=1||len(out.Items[0].Fields)!=3||len(out.Items[0].Profile.History)!=1{t.Fatal(out)}
 i:=out.Items[0]
 for j,f:=range i.Fields{if f.Name=="个人评分"{i.Fields[j].Value="6";if save(db,i)==nil{t.Fatal("rating bound")};i.Fields[j].Value="5"}}
 must(save(db,i))
 clone,e:=newLibrary(t.TempDir());must(e);defer clone.public.Close()
 must(copyLibrary(db,clone.public))
 var check Result
 must(collect(clone.public,false,Request{Criteria:Criteria{Rating:5,State:"已看",Favorite:true}},&check))
 if check.Total!=1||len(check.Items[0].Profile.History)!=1{t.Fatal(check)}
 i=check.Items[0];i.Tags="笔记";must(save(clone.public,i))
 o,e:=overview(clone.public);must(e);if o.Watched!=0||o.Rated!=0{t.Fatal(o)}
 if changeRule(db,"dropProperty",Rule{Path:profileTag,Name:"星标"})==nil{t.Fatal("managed definition")}
}

func TestDerivedFileFields(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
 must(save(db,Item{Title:"Demo",Tags:"影片"}))
 tx,e:=db.Begin();must(e);defer tx.Rollback()
 _,e=tx.Exec(`INSERT INTO roots(path) VALUES('demo');
 INSERT INTO videos VALUES('demo.mp4','demo',1,1234,5,0);
 INSERT INTO technical VALUES('demo.mp4',1234,5,'{"Width":1920,"Height":1080,"Codec":"h264","FPS":30}');`);must(e)
 _,e=newFile(tx,1,"视频",1,"demo.mp4","");must(e);must(tx.Commit())
 req:=Request{Tag:"文件",Criteria:Criteria{FieldName:"视频宽度",FieldValue:"1920",Exact:true}}
 var a,b Result
 must(collect(db,false,req,&a))
 if a.Total!=1||len(a.Items[0].Derived)!=6{t.Fatal(a)}
 i:=a.Items[0];i.Fields=[]Field{{"视频宽度","数字","100"}}
 if save(db,i)==nil{t.Fatal("forged probe field")}
 _,e=db.Exec("UPDATE videos SET mtime=6");must(e)
 must(collect(db,false,req,&b));if b.Total!=0{t.Fatal("stale probe")}
}
