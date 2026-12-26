package main

import (
 "context"
 "net/http"
 "net/http/httptest"
 "testing"
)

func TestProviderTLS(t *testing.T){
 h:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/movie/ABC-123":w.Write([]byte(`{"title":"fixture"}`))
  case "/image/ABC-123":w.Write([]byte("fixture-cover"))
  default:http.Redirect(w,r,"/movie/ABC-123",http.StatusFound)
  }
 }))
 defer h.Close()
 old:=http.DefaultTransport;http.DefaultTransport=h.Client().Transport
 defer func(){http.DefaultTransport=old}()
 for _,tc:=range []struct{path,code string;ok bool}{
  {"/movie/{code}","ABC-123",true},{"/image/{code}","ABC-123",true},{"/redirect/{code}","ABC-123",false},{"/movie/{code}","../abc",false},
 }{
  b,e:=remote(context.Background(),h.URL+tc.path,tc.code,512)
  if (e==nil&&len(b)>0)!=tc.ok{t.Fatal(tc,e)}
 }
 if _,e:=remote(context.Background(),h.URL+"/movie/{code}","ABC-123",2);e==nil{t.Fatal("size")}
}
func TestCombinedSearch(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 if e=save(db,Item{Title:"sample",Tags:"媒体/测试",Fields:[]Field{{"片商","文本","Studio"},{"发行日期","日期","2021-05-30"}}});e!=nil{t.Fatal(e)}
 _,e=db.Exec(`INSERT INTO roots(path) VALUES('dir');INSERT INTO videos VALUES('a','dir',1,1,1,0),('b','dir',1,1,1,0);
 INSERT INTO technical VALUES('a',1,1,'{"Codec":"hevc","Width":7680,"FPS":30}'),('b',1,1,'{"Codec":"h264","Width":1920,"FPS":60}');`)
 if e!=nil{t.Fatal(e)}
 c:=Criteria{Studio:"studio",From:2020,To:2025,Width:7000,Codec:"hevc",FPS:30,Status:"online"}
 check:=func(want int){var r Result;if e:=collect(db,true,Request{Wall:true,Tag:"媒体",Criteria:c},&r);e!=nil||r.Total!=want{t.Fatal(e,r.Total,want)}}
 check(1);c.FPS=59.94;check(0);c.FPS=0;c.Exclude="媒体/测试";check(0)
}
