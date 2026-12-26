package main

import (
 "bytes"
 "encoding/json"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 c "github.com/xiechgui/Kollection/internal/catalog"
 "testing"
)

func shelfCall(t *testing.T,s *Shelf,in bookRequest,status int)[]byte{
 t.Helper()
 buf,_:=json.Marshal(in)
 r:=httptest.NewRequest("POST","http://localhost/libraries",bytes.NewReader(buf))
 r.Header.Set("Content-Type","application/json");r.Header.Set("Origin","http://localhost")
 w:=httptest.NewRecorder();s.manage(w,r)
 if w.Code!=status{t.Fatalf("library %s got %d want %d %s",in.Op,w.Code,status,w.Body.String())}
 return w.Body.Bytes()
}
func shelfOpen(t *testing.T,s *Shelf,id,password string)string{
 t.Helper()
 var result struct{Token string}
 if json.Unmarshal(shelfCall(t,s,bookRequest{Op:"open",ID:id,Password:password,Reveal:true},200),&result)!=nil||result.Token==""{t.Fatal("missing session")}
 return result.Token
}
func shelfAPI(t *testing.T,s *Shelf,token string,in c.Command,status int)string{
 t.Helper()
 buf,_:=json.Marshal(in)
 r:=httptest.NewRequest("POST","http://localhost/api",bytes.NewReader(buf))
 r.Header.Set("Content-Type","application/json");r.Header.Set("Origin","http://localhost");r.Header.Set("X-Session",token)
 w:=httptest.NewRecorder();s.route(w,r)
 if w.Code!=status{t.Fatalf("api %s got %d want %d",in.Op,w.Code,status)}
 return w.Body.String()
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
    raw:=shelfCall(t,s,bookRequest{Op:"create",Name:name,Hidden:true,Encrypted:true,Password:key},200)
    if json.Unmarshal(raw,&b)!=nil||!b.Encrypted||!b.Hidden{t.Fatal("metadata")}
    if strings.Contains(string(shelfCall(t,s,bookRequest{Op:"list"},200)),name){t.Fatal("hidden")}
    shelfCall(t,s,bookRequest{Op:"open",ID:b.ID,Reveal:true,Password:"wrong"},409)
    token:=shelfOpen(t,s,b.ID,key)
    shelfAPI(t,s,token,c.Command{Op:"save",Item:c.Item{Name:"private sample"}},200)
    read:=c.Command{Op:"read"}
    shelfAPI(t,s,"",read,403)
    if strings.Contains(shelfAPI(t,s,shelfOpen(t,s,"public",""),read,200),"private sample"){t.Fatal("scope")}
    shelfAPI(t,s,token,c.Command{Op:"lock"},204)
    shelfAPI(t,s,token,read,403)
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
    shelfAPI(t,s,token,c.Command{Op:"starter"},200)
    before:=shelfAPI(t,s,token,c.Command{Op:"save",Revision:1,Item:c.Item{Name:"sample"}},200)
    const key="sample-passphrase-1234"
    for _,on:=range []bool{true,false}{
        shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Encrypted:on,Password:key},200)
        shelfAPI(t,s,token,c.Command{Op:"read"},403)
        pw:=""
        if on{pw=key}
        token=shelfOpen(t,s,"public",pw)
        if shelfAPI(t,s,token,c.Command{Op:"read"},200)!=before{t.Fatal("data changed")}
    }
}
