package main

import (
 "testing"
 "strings"
)

func TestOptionalMediaModule(t *testing.T){
 s,e:=openShelf(t.TempDir());if e!=nil{t.Fatal(e)};defer s.close()
 token:=shelfOpen(t,s,"public","")
 db:=s.find("public").app.sessions[token].db
 if mediaActive(db){t.Fatal("unexpected media module")}
 shelfAPI(t,s,token,Request{Op:"plugins"},403)
 shelfAPI(t,s,token,Request{Op:"setPreset",Key:"影片",Replace:true},200)
 if mediaActive(db){t.Fatal("preset changed module setting")}
 if _,e=db.Exec("INSERT INTO roots(path) VALUES('demo')");e!=nil{t.Fatal(e)}
 if !mediaActive(db){t.Fatal("legacy scan not detected")}
 shelfAPI(t,s,token,Request{Op:"setModule",Key:"media"},200)
 shelfAPI(t,s,token,Request{Op:"plugins"},403)
 if strings.Contains(shelfAPI(t,s,token,Request{Op:"list"},200),"demo"){t.Fatal("disabled roots")}
 shelfAPI(t,s,token,Request{Op:"setModule",Key:"media",Replace:true},200)
 shelfAPI(t,s,token,Request{Op:"plugins"},200)
 if !strings.Contains(shelfAPI(t,s,token,Request{Op:"list"},200),"demo"){t.Fatal("index lost")}
 shelfAPI(t,s,token,Request{Op:"setModule",Key:"other",Replace:true},409)
}

func TestGenericRelatedItems(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 first:=Item{Title:"First",Tags:"展览",RelatedItems:[]RelatedInput{{Role:"策展",Title:"Example",Tag:"人物/策展人"}}}
 if e=save(db,first);e!=nil{t.Fatal(e)}
 first.Title="Second"
 if e=save(db,first);e!=nil{t.Fatal(e)}
 count:=func(q string,want int){
  var n int
  if err:=db.QueryRow(q).Scan(&n);err!=nil||n!=want{t.Fatal(q,n,err)}
 }
 count("SELECT count(*) FROM items",3)
 count("SELECT count(*) FROM links WHERE role='策展' AND target=2",2)
 first.RelatedItems=append(first.RelatedItems,RelatedInput{Role:"作者",Title:"Provisional",Tag:"人物/作者"},RelatedInput{Title:"invalid",Tag:"a//b"})
 if save(db,first)==nil{t.Fatal("invalid target accepted")}
 count("SELECT count(*) FROM items",3)
 if e=save(db,Item{Title:"Example",Tags:"人物/策展人"});e!=nil{t.Fatal(e)}
 first.RelatedItems=first.RelatedItems[:1]
 if save(db,first)==nil{t.Fatal("ambiguous name")}
 count("SELECT count(*) FROM items",4)
}
