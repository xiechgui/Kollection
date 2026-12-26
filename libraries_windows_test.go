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
func shelfAPI(t *testing.T,s *Shelf,token string,in Request,status int)string{
 t.Helper()
 buf,_:=json.Marshal(in)
 r:=httptest.NewRequest("POST","http://localhost/api",bytes.NewReader(buf))
 r.Header.Set("Content-Type","application/json");r.Header.Set("Origin","http://localhost");r.Header.Set("X-Session",token)
 w:=httptest.NewRecorder();s.route(w,r)
 if w.Code!=status{t.Fatalf("api %s got %d want %d",in.Op,w.Code,status)}
 return w.Body.String()
}
func TestLibraryMatrix(t *testing.T){
 dir:=t.TempDir()
 s,e:=openShelf(dir);if e!=nil{t.Fatal(e)}
 defer func(){s.close()}()
 if other,err:=openShelf(dir);err==nil{other.close();t.Fatal("directory opened twice")}
 const key="sample-passphrase-1234"
 if _,err:=os.Stat(filepath.Join(dir,"store.db"));!os.IsNotExist(err){t.Fatal("automatic encrypted store")}
 sessions:=map[string]string{}
 for n,name:=range []string{"Work","Books","Travel","Records"}{
  hidden,encrypted:=n&1!=0,n&2!=0
  pw:="";if encrypted{pw=key}
  var b Book
  if json.Unmarshal(shelfCall(t,s,bookRequest{Op:"create",Name:name,Password:pw,Encrypted:encrypted,Hidden:hidden},200),&b)!=nil||b.Encrypted!=encrypted||b.Hidden!=hidden||b.ID==""{t.Fatal("book metadata",name)}
  if hidden{shelfCall(t,s,bookRequest{Op:"open",ID:b.ID,Password:pw},409)}
  if encrypted{shelfCall(t,s,bookRequest{Op:"open",ID:b.ID,Reveal:true,Password:"wrong-password"},409)}
  token:=shelfOpen(t,s,b.ID,pw);sessions[name]=token
  shelfAPI(t,s,token,Request{Op:"add",Item:Item{Title:"sample-"+name,Private:true}},204)
  shelfAPI(t,s,token,Request{Op:"add",Item:Item{Title:"wrong"}},403)
  shelfAPI(t,s,token,Request{Op:"backup",Password:pw},200)
  data:=shelfAPI(t,s,token,Request{Op:"backups"},200)
  var backups []string
  if json.Unmarshal([]byte(data),&backups)!=nil||len(backups)!=1{t.Fatal("backup isolation",data)}
 }
 for name,token:=range sessions{
  list:=shelfAPI(t,s,token,Request{Op:"list"},200)
  if !strings.Contains(list,"sample-"+name)||strings.Count(list,"sample-")!=1{t.Fatal("mixed libraries")}
 }
 shelfAPI(t,s,"",Request{Op:"list"},403)
 shelfAPI(t,s,"public."+strings.Split(sessions["Books"],".")[1],Request{Op:"list"},403)
 s.close();s,e=openShelf(dir);if e!=nil{t.Fatal(e)}
 data:=string(shelfCall(t,s,bookRequest{Op:"list"},200))
 if strings.Contains(data,"Records")||strings.Contains(data,"Books")||!strings.Contains(data,"Travel"){t.Fatal(data)}
 if _,e=s.apply(bookRequest{Op:"list",Reveal:true},true);e==nil{t.Fatal("remote reveal")}
 for name,token:=range sessions{
  pw:="";if name=="Travel"||name=="Records"{pw=key}
  fresh:=shelfOpen(t,s,strings.Split(token,".")[0],pw)
  if !strings.Contains(shelfAPI(t,s,fresh,Request{Op:"list"},200),"sample-"+name){t.Fatal("reopen")}
 }
}

func TestLibraryConversion(t *testing.T){
 dir:=t.TempDir()
 s,e:=openShelf(dir);if e!=nil{t.Fatal(e)};defer func(){s.close()}()
 const key="local-demo-passphrase"
 b:=s.find("public")
 session:=shelfOpen(t,s,"public","")
 db:=b.app.sessions[session].db
 if e=saveBundle(db,Item{Title:marker,Tags:"资料",Note:"example"},nil,[]Asset{{Name:"a.txt",Data:[]byte("sample bytes")}});e!=nil{t.Fatal(e)}
 if _,e=enqueue(db,Harvest{URL:"https://example.org/a",Title:"preserved"});e!=nil{t.Fatal(e)}
 if _,e=templateState(db,Request{Op:"setPreset",Key:"游戏",Replace:true});e!=nil{t.Fatal(e)}
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Encrypted:true,Password:"short"},409)
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Encrypted:true,Password:key},200)
 shelfAPI(t,s,session,Request{Op:"list"},403)
 raw,e:=os.ReadFile(b.file);if e!=nil||bytes.Contains(raw,[]byte(marker)){t.Fatal("plaintext after conversion")}
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Password:"wrong-key-long"},409)
 shelfCall(t,s,bookRequest{Op:"edit",ID:"public",Name:"Archive",Hidden:true,Password:key},200)
 if string(shelfCall(t,s,bookRequest{Op:"list"},200))!="[]\n"{t.Fatal("hidden default")}
 s.close();s,e=openShelf(dir);if e!=nil{t.Fatal(e)}
 session=shelfOpen(t,s,"public",key)
 if !strings.Contains(shelfAPI(t,s,session,Request{Op:"list"},200),marker){t.Fatal("missing item")}
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Reveal:true,Password:key},200)
 if !s.find("public").Hidden||s.find("public").Encrypted{t.Fatal("coupled controls")}
 shelfCall(t,s,bookRequest{Op:"edit",ID:"public",Name:"Archive",Reveal:true},200)
 session=shelfOpen(t,s,"public","")
 db=s.find("public").app.sessions[session].db
 var body []byte;var n int
 if db.QueryRow("SELECT data FROM assets").Scan(&body)!=nil||string(body)!="sample bytes"{t.Fatal("missing asset")}
 if db.QueryRow("SELECT count(*) FROM harvest").Scan(&n)!=nil||n!=1{t.Fatal("queue")}
 if !strings.Contains(shelfAPI(t,s,session,Request{Op:"templateState"},200),"游戏"){t.Fatal("template preferences")}
}
func TestLegacyLibraryRegistration(t *testing.T){
 dir:=t.TempDir()
 l,e:=newLibrary(dir);if e!=nil{t.Fatal(e)}
 token,e:=l.unlock("legacy-example-123",true);if e!=nil{t.Fatal(e)}
 if e=save(l.sessions[token].db,Item{Title:marker});e!=nil{t.Fatal(e)}
 l.lock(token);l.public.Close()
 s,e:=openShelf(dir);if e!=nil{t.Fatal(e)};defer s.close()
 if b:=s.find("store");b==nil||!b.Encrypted||!b.Hidden{t.Fatal("legacy library")}
 tkn:=shelfOpen(t,s,"store","legacy-example-123")
 if !strings.Contains(shelfAPI(t,s,tkn,Request{Op:"list"},200),marker){t.Fatal("legacy content")}
}

func TestRecoveryIsolation(t *testing.T){
 dir:=t.TempDir()
 s,e:=openShelf(dir);if e!=nil{t.Fatal(e)}
 var b Book
 if e=json.Unmarshal(shelfCall(t,s,bookRequest{Op:"create",Name:"Hidden",Hidden:true},200),&b);e!=nil{t.Fatal(e)}
 f:=s.find(b.ID).file
 s.close()
 if e=os.Rename(f,f+".away");e!=nil{t.Fatal(e)}
 s,e=openShelf(dir);if e!=nil{t.Fatal(e)}
 if !s.find(b.ID).Unavailable{t.Fatal("unavailable")}
 shelfOpen(t,s,"public","")
 s.close()
 if e=os.Rename(f+".away",f);e!=nil{t.Fatal(e)}
 path:=filepath.Join(dir,"libraries.json")
 if e=os.WriteFile(path,[]byte("{"),0600);e!=nil{t.Fatal(e)}
 s,e=openShelf(dir);if e!=nil{t.Fatal(e)}
 if got:=s.find(b.ID);got==nil||got.Name!="Hidden"||!got.Hidden||got.Unavailable{t.Fatal("catalog recovery")}
 s.close()
 for _,file:=range []string{path,filepath.Join(dir,"libraries.recovery.json")}{if e=os.Remove(file);e!=nil{t.Fatal(e)}}
 s,e=openShelf(dir);if e!=nil{t.Fatal(e)};defer s.close()
 if got:=s.find(b.ID);got==nil||!got.Hidden||got.Unavailable{t.Fatal("scan recovery")}
 shelfOpen(t,s,b.ID,"")
}
func TestRekeyRestoreDraft(t *testing.T){
 s,e:=openShelf(t.TempDir());if e!=nil{t.Fatal(e)};defer s.close()
 const pw="first-sample-password"
 const next="second-sample-password"
 token:=shelfOpen(t,s,"public","")
 key:=randomKey(16)
 shelfAPI(t,s,token,Request{Op:"draftWrite",Key:key,Value:`{"Item":{"Title":"unfinished"}}`},200)
 var files []string
 if json.Unmarshal([]byte(shelfAPI(t,s,token,Request{Op:"backup"},200)),&files)!=nil||len(files)!=1{t.Fatal("plain backup")}
 plain:=files[0]
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Encrypted:true,Password:pw},200)
 token=shelfOpen(t,s,"public",pw)
 if !strings.Contains(shelfAPI(t,s,token,Request{Op:"drafts"},200),"unfinished"){t.Fatal("draft lost")}
 shelfAPI(t,s,token,Request{Op:"draftDelete",Key:key},200)
 shelfAPI(t,s,token,Request{Op:"restore",Snapshot:plain,Password:pw},200)
 token=shelfOpen(t,s,"public",pw)
 if !strings.Contains(shelfAPI(t,s,token,Request{Op:"draftRead",Key:key},200),"unfinished"){t.Fatal("restore")}
 if e=json.Unmarshal([]byte(shelfAPI(t,s,token,Request{Op:"backup",Password:pw},200)),&files);e!=nil{t.Fatal(e)}
 encrypted:=files[0]
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Encrypted:true,OldPassword:"wrong",Password:next},409)
 shelfCall(t,s,bookRequest{Op:"encrypt",ID:"public",Encrypted:true,OldPassword:pw,Password:next},200)
 shelfCall(t,s,bookRequest{Op:"open",ID:"public",Password:pw},409)
 token=shelfOpen(t,s,"public",next)
 shelfAPI(t,s,token,Request{Op:"restore",Snapshot:encrypted,Password:next,SnapshotPassword:pw},200)
 shelfOpen(t,s,"public",next)
}
