package main
import (
 "testing"
 "net/http/httptest"
 "strings"
 "encoding/json"
 "time"
)
func TestIsolation(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 defer l.public.Close()
 call:=func(op,token string,i Item,code int)string{
  data,_:=json.Marshal(Request{Op:op,Password:"demo-only-for-tests",Item:i})
  req:=httptest.NewRequest("POST","http://localhost/api",strings.NewReader(string(data)))
  req.Header.Set("Origin","http://localhost")
  req.Header.Set("Content-Type","application/json")
  req.Header.Set("X-Session",token)
  w:=httptest.NewRecorder();l.api(w,req)
  if w.Code!=code{t.Fatalf("%s got %d want %d",op,w.Code,code)}
  return w.Body.String()
 }
 var token string
 empty:=Item{}
 call("add","plain",Item{Title:"common"},204)
 token,e=l.unlock("demo-only-for-tests",true);if e!=nil{t.Fatal(e)}
 private:=Item{Title:marker}
 call("add","",private,403)
 call("add",token,private,204)
 if !strings.Contains(call("list",token,empty,200),marker)||strings.Contains(call("list","plain",empty,200),marker){t.Fatal("isolation")}
 call("lock",token,empty,204)
 call("list",token,empty,403)
 token,e=l.unlock("demo-only-for-tests",false);if e!=nil{t.Fatal(e)}
 if !strings.Contains(call("list",token,empty,200),marker){t.Fatal("reopen")}
 s:=l.sessions[token];s.until=time.Now().Add(-time.Second);l.sessions[token]=s
 l.expire();call("list",token,empty,403)
}

func TestCatalog(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 add:=func(i Item){if err:=save(db,i);err!=nil{t.Fatal(err)}}
 add(Item{Title:"作者甲"});add(Item{Title:"出版社"})
 add(Item{Title:"原题",Tags:"图书/技术/编程 收藏",Fields:[]Field{{"年份","数字","2026"},{"首版","日期","2026-02-01"},{"已读","布尔","是"},{"语种","文本","日文"}},Links:[]Link{{Role:"作者",Target:1},{Role:"出版",Target:2}}})
 get:=func(q,tag string)Result{var r Result;if err:=collect(db,false,Request{Query:q,Tag:tag},&r);err!=nil{t.Fatal(err)};return r}
 r:=get("作者甲","图书")
 if r.Total!=1||len(r.Items[0].Fields)!=4||len(r.Items[0].Links)!=2||get("日文","图书/技术").Total!=1{t.Fatal(r)}
 // Share definitions with the replacement tag before removing the original.
 tx,e:=db.Begin();if e!=nil{t.Fatal(e)}
 if e=registerPaths(tx,[]string{"书籍"});e!=nil{t.Fatal(e)}
 if _,e=tx.Exec("INSERT INTO bindings SELECT '书籍','',name,required,initial,position,section,caption FROM bindings WHERE path='图书/技术/编程'; INSERT INTO tag_roles SELECT '书籍',role FROM tag_roles WHERE path='图书/技术/编程'");e!=nil{t.Fatal(e)}
 if e=tx.Commit();e!=nil{t.Fatal(e)}
 i:=r.Items[0];i.Title="新版";i.Tags="书籍";add(i)
 if save(db,i)==nil||get("","图书").Total!=0{t.Fatal("stale edit")}
 i.Rev++;i.Links[0].Target=999
 if save(db,i)==nil||get("作者甲","书籍").Total!=1{t.Fatal("link rollback")}
 i.Links=nil;i.Fields[0].Value="not-number";if save(db,i)==nil{t.Fatal("number")}
 for n:=0;n<31;n++{add(Item{Title:"分页"})}
 var page Result;if e=collect(db,false,Request{Query:"分页",Offset:30},&page);e!=nil||len(page.Items)!=1||page.Total!=31{t.Fatal(page,e)}
}
