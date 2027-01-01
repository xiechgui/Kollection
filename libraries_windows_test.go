package main

import (
 "bytes"
 "encoding/json"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func call(t *testing.T,s *Shelf,token,method,path,raw string,status int,revision ...string)string{
    t.Helper()
    r:=httptest.NewRequest(method,"http://localhost/api/v1/"+path,strings.NewReader(raw))
    r.Header.Set("Content-Type","application/json")
    r.Header.Set("X-Kollection-Client","integration-test")
    r.Header.Set("X-Session",token)
    if len(revision)>0{r.Header.Set("X-Revision",revision[0])}
    if strings.HasPrefix(path,"libraries"){r.Header.Set("X-Desktop-Key",s.desktopKey)}
    w:=httptest.NewRecorder()
    s.v1(w,r)
    if w.Code!=status{t.Fatalf("%s %s got %d want %d %s",method,path,w.Code,status,w.Body.String())}
    return w.Body.String()
}
func shelfOpen(t *testing.T,s *Shelf,id,password string)string{
    t.Helper()
    var result struct{Token string}
    buf,_:=json.Marshal(bookInput{Password:password})
    raw:=call(t,s,"","POST","libraries/"+id+"/unlock?reveal=true",string(buf),200)
    if json.Unmarshal([]byte(raw),&result)!=nil||result.Token==""{t.Fatal("missing session")}
    return result.Token
}
func TestLibraryAccess(t *testing.T){
    root:=t.TempDir()
    s,e:=openShelf(root)
    if e!=nil{t.Fatal(e)}
    defer s.close()
    if other,e:=openShelf(root);e==nil{other.close();t.Fatal("second instance")}
    const key="sample-passphrase-1234"
    const name="sample-hidden"
    var b Book
    raw:=call(t,s,"","POST","libraries",`{"name":"sample-hidden","hidden":true,"encrypted":true,"password":"sample-passphrase-1234"}`,200)
    if json.Unmarshal([]byte(raw),&b)!=nil||!b.Encrypted||!b.Hidden{t.Fatal("metadata")}
    if strings.Contains(call(t,s,"","GET","libraries","",200),name){t.Fatal("hidden")}
    call(t,s,"","POST","libraries/"+b.ID+"/unlock?reveal=true",`{"password":"wrong"}`,403)
    token:=shelfOpen(t,s,b.ID,key)
    call(t,s,token,"POST","items",`{"name":"private sample"}`,200)
    call(t,s,"","GET","items","",403)
    if strings.Contains(call(t,s,shelfOpen(t,s,"public",""),"GET","items","",200),"private sample"){t.Fatal("scope")}
    call(t,s,token,"POST","lock","",204)
    call(t,s,token,"GET","items","",403)
    path:=filepath.Join(root,"libraries",b.ID,"library.db")
    data,e:=os.ReadFile(path)
    if e!=nil||bytes.Contains(data,[]byte("private sample")){t.Fatal("encryption")}
}
func TestRoundTrip(t *testing.T){
    root:=t.TempDir()
    s,e:=openShelf(root)
    if e!=nil{t.Fatal(e)}
    defer s.close()
    token:=shelfOpen(t,s,"public","")
    call(t,s,token,"POST","tags",`{"name":"作品"}`,200,"0")
    call(t,s,token,"POST","items",`{"name":"sample"}`,200)
    before:=call(t,s,token,"GET","items","",200)
    const key="sample-passphrase-1234"
    for _,on:=range []bool{true,false}{
        body,_:=json.Marshal(bookInput{Password:key,Encrypted:on})
        call(t,s,"","PUT","libraries/public/encryption",string(body),200)
        call(t,s,token,"GET","items","",403)
        pw:=""
        if on{pw=key}
        token=shelfOpen(t,s,"public",pw)
        if call(t,s,token,"GET","items","",200)!=before{t.Fatal("data changed")}
    }
}
