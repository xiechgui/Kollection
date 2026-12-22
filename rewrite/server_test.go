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
 call("add","",Item{Title:"common"},204)
 json.Unmarshal([]byte(call("create","",empty,200)),&token)
 private:=Item{Title:marker,Private:true}
 call("add","",private,403)
 call("add",token,private,204)
 if !strings.Contains(call("list",token,empty,200),marker)||strings.Contains(call("list","",empty,200),marker){t.Fatal("isolation")}
 call("lock",token,empty,204)
 call("list",token,empty,403)
 json.Unmarshal([]byte(call("unlock","",empty,200)),&token)
 if !strings.Contains(call("list",token,empty,200),marker){t.Fatal("reopen")}
 s:=l.sessions[token];s.until=time.Now().Add(-time.Second);l.sessions[token]=s
 l.expire();call("list",token,empty,403)
}
