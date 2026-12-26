package main

import (
 "bytes"
 "encoding/base64"
 "encoding/json"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestAssets(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 token,e:=l.unlock("assets-example-only",true);if e!=nil{t.Fatal(e)}
 defer l.lock(token)
 call:=func(r Request,session string,status int)[]byte{
  t.Helper()
  body,_:=json.Marshal(r)
  req:=httptest.NewRequest("POST","http://localhost/api",bytes.NewReader(body))
  req.Header.Set("Origin","http://localhost");req.Header.Set("Content-Type","application/json");req.Header.Set("X-Session",session)
  rec:=httptest.NewRecorder();l.api(rec,req)
  if rec.Code!=status{t.Fatalf("%s status %d want %d",r.Op,rec.Code,status)}
  return rec.Body.Bytes()
 }
 png,_:=base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
 a:=Request{Op:"add",Item:Item{Title:"Bundle"},Files:[]Asset{
  {Name:"IMAGE.PNG",Data:png},{Name:"guide.pdf",Data:[]byte("%PDF-demo")},{Path:"D:\\samples\\movie.mp4"},
  {Name:"book.epub",Data:[]byte("example")},{Name:"music.mp3",Data:[]byte("example")},
 }}
 call(a,"plain",204)
 call(Request{Op:"add",Item:Item{Title:"private"},Files:[]Asset{{Name:"secret.txt",Data:[]byte("secret")}}},token,204)
 r:=Request{Op:"asset",Focus:1,Cursor:1}
 call(r,"",403)
 if string(call(r,token,200))!="secret"{t.Fatal("scope")}
 
 if !bytes.Equal(call(r,"plain",200),png){t.Fatal("original")}
 r.Kind="thumb"
 if !bytes.HasPrefix(call(r,"plain",200),[]byte{255,216}){t.Fatal("preview")}
 r.Kind="";r.Cursor=3;call(r,"plain",404)
 r.Cursor=1
 list:=string(call(Request{Op:"list",Query:"guide.pdf"},"plain",200))
 var result Result
 if json.Unmarshal([]byte(list),&result)!=nil||len(result.Items)!=1||len(result.Items[0].Assets)!=5||strings.Contains(list,"iVBOR")||strings.Contains(list,"secret"){t.Fatal("metadata only",list)}
 var nodes Result
 if e=collect(db,false,Request{Tag:"文件"},&nodes);e!=nil||nodes.Total!=5{t.Fatal("resource count",nodes.Total,e)}
 var file Item
 for _,node:=range nodes.Items{if node.Title=="IMAGE.PNG"{file=node}}
 if file.ID==0||len(file.Assets)!=1||len(file.Links)!=1||file.Links[0].Target!=1{t.Fatal("resource",file)}
 file.Tags+=" 摄影";file.Fields=[]Field{{"文件备注","文本","样例"}}
 call(Request{Op:"edit",Item:file},"plain",204)
 if !bytes.Equal(call(Request{Op:"asset",Focus:file.ID,Cursor:1},"plain",200),png){t.Fatal("file bytes")}
 i:=result.Items[0];i.Title="edited"
 change:=Request{Op:"edit",Item:i,Files:[]Asset{{ID:2},{ID:1},{ID:1}}}
 call(change,"plain",409)
 change.Files=[]Asset{{ID:2},{ID:1}}
 call(change,"plain",204);call(change,"plain",409)
 call(Request{Op:"add",Item:Item{Title:"bad"},Files:[]Asset{{ID:1}}},"plain",409)
 call(Request{Op:"add",Item:Item{Title:"bad"},Files:[]Asset{{Name:"bad.jpg",Data:[]byte("bad")}}},"plain",409)
 call(Request{Op:"add",Item:Item{Title:"bad"},Files:[]Asset{{Path:"relative"}}},"plain",409)
 nodes=Result{}
 if e=collect(db,false,Request{Tag:"文件"},&nodes);e!=nil||nodes.Total!=5{t.Fatal("detaching removed original",e)}
 clone,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer clone.public.Close()
 if e=copyLibrary(db,clone.public);e!=nil{t.Fatal(e)}
 out:=Result{}
 if e=collect(clone.public,false,Request{},&out);e!=nil||len(out.Items)!=1||len(out.Items[0].Assets)!=2||out.Items[0].Assets[0].ID!=2{t.Fatal("order/backup",e)}
 if e=sendAsset(httptest.NewRecorder(),clone.public,r);e!=nil{t.Fatal("snapshot bytes",e)}
 i.Rev++
 call(Request{Op:"discard",Item:i},"plain",204);call(r,"plain",404)
 i.Rev++;call(Request{Op:"recover",Item:i},"plain",204);call(r,"plain",200)
}
