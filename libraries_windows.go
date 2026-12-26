package main

import (
 "database/sql"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "sync"
 "syscall"
 "time"
)

// One runtime per physical store. Scope is fixed by the session, never by a
// client-provided file name. Metadata has no passwords or derived secrets.
type bookLabel struct {
 ID string
 Name string
 Hidden bool
 Startup bool
 Archived bool
}
type Book struct {
 bookLabel
 Encrypted,Unavailable,Busy bool
 Bytes int64
 file,backups string
 app *Library
}
type Shelf struct {
 sync.Mutex
 root string
 guard syscall.Handle
 books []*Book
}
type bookRequest struct {
 Op,ID,Name,Password,OldPassword string
 Startup,Archived bool
 Encrypted,Hidden,Reveal bool
}
var bookID=regexp.MustCompile("^[a-f0-9]{32}$")
var errCredentials=errors.New("credentials")
var errInUse=errors.New("running")
var errDuplicate=errors.New("duplicate")

func(s *Shelf) find(id string)*Book{
 for _,b:=range s.books{if b.ID==id{return b}}
 return nil
}
func(s *Shelf) entry(label bookLabel)(*Book,error){
 b:=&Book{bookLabel:label}
 switch label.ID{
 case "public","store":b.file=filepath.Join(s.root,b.ID+".db")
 default:
  if !bookID.MatchString(b.ID){return nil,invalid}
  b.file=filepath.Join(s.root,"libraries",b.ID,"library.db")
 }
 b.app=&Library{book:b,folder:filepath.Dir(b.file),sessions:map[string]Session{}}
 return b,nil
}
func(b *Book) paths(){
 dir:=filepath.Join(filepath.Dir(b.file),"backups")
 if b.ID=="public"&&b.Encrypted||b.ID=="store"&&!b.Encrypted{dir=filepath.Join(dir,b.ID)}
 b.backups=dir
}
func detectEncryption(path string)(bool,error){
 f,e:=os.Open(path);if e!=nil{return false,e};defer f.Close()
 var header [16]byte
 if _,e=io.ReadFull(f,header[:]);e!=nil{return false,e}
 return string(header[:])!="SQLite format 3\x00",nil
}
func(s *Shelf) save()error{
 labels:=[]bookLabel{}
 for _,b:=range s.books{labels=append(labels,b.bookLabel)}
 f,e:=os.CreateTemp(s.root,".catalog-*");if e!=nil{return e}
 defer os.Remove(f.Name())
 e=json.NewEncoder(f).Encode(labels)
 if e==nil{e=f.Sync()}
 if err:=f.Close();e==nil{e=err}
 if e!=nil{return e}
 if e=os.Rename(f.Name(),filepath.Join(s.root,"libraries.json"));e!=nil{return e}
 // Recovery metadata is advisory. Recovered labels always start hidden.
 if data,err:=json.Marshal(labels);err==nil{
  if err=os.WriteFile(filepath.Join(s.root,"libraries.recovery.tmp"),data,0600);err==nil{
   os.Rename(filepath.Join(s.root,"libraries.recovery.tmp"),filepath.Join(s.root,"libraries.recovery.json"))
  }
 }
 return nil
}
func openShelf(root string)(*Shelf,error){
 name,e:=syscall.UTF16PtrFromString(filepath.Join(root,".kollection.lock"));if e!=nil{return nil,e}
 guard,e:=syscall.CreateFile(name,syscall.GENERIC_READ|syscall.GENERIC_WRITE,0,nil,syscall.OPEN_ALWAYS,syscall.FILE_ATTRIBUTE_NORMAL,0)
 if e!=nil{return nil,e}
 s:=&Shelf{root:root,guard:guard}
 success:=false
 defer func(){if !success{s.close()}}()
 if e=s.loadCatalog();e!=nil{return nil,e}
 success=true
 return s,nil
}
func(s *Shelf) close(){
 for _,b:=range s.books{b.app.Lock();b.stop();b.app.Unlock()}
 syscall.CloseHandle(s.guard)
}
func(b *Book) create(key string)error{
 if key!=""&&len([]rune(key))<12{return invalid}
 if e:=os.MkdirAll(filepath.Dir(b.file),0700);e!=nil{return e}
 f,e:=os.OpenFile(b.file,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e}
 f.Close()
 db,e:=open(b.file,key)
 if e==nil{
  e=schema(db)
  if err:=db.Close();e==nil{e=err}
 }
 if e==nil{
  var encrypted bool
  encrypted,e=detectEncryption(b.file)
  if e==nil&&encrypted!=(key!=""){e=invalid}
 }
 if e!=nil{os.Remove(b.file)}
 return e
}
func(b *Book) connect(key string)(*sql.DB,error){
 if b.Encrypted!=(key!=""){return nil,errCredentials}
 if _,e:=os.Stat(b.file);e!=nil{return nil,e}
 db,e:=open(b.file,key);if e!=nil{return nil,errCredentials}
 var n int
 if e=db.QueryRow("SELECT count(*) FROM items").Scan(&n);e==nil{e=schema(db)}
 if e!=nil{db.Close();return nil,e}
 return db,nil
}
func(b *Book) startBackground()error{
 if b.Hidden||b.Encrypted{return nil}
 db,e:=b.connect("");if e!=nil{return e}
 b.app.public=db
 return nil
}
// Hold the app mutex when invalidating access. An in-flight API invocation
// that released this mutex must revalidate its token before returning data.
func(b *Book) stop(){
 l:=b.app
 l.bridge=pairing{}
 for token:=range l.sessions{l.lock(token)}
 if j:=l.running;j!=nil{l.stopHarvest(j.db,j.id,"")}
 if l.public!=nil{l.public.Close();l.public=nil}
}
func(b *Book) enter(key string,lan bool)(string,error){
 db,e:=b.connect(key);if e!=nil{return "",e}
 if !lan&&mediaActive(db)&&b.app.worker==""&&b.app.cancel==nil{reconnect(db)}
 t:=b.ID+"."+randomKey(32)
 until:=time.Now().Add(idle)
 if !b.Encrypted&&!b.Hidden{until=time.Now().Add(24*time.Hour)}
 b.app.sessions[t]=Session{lan,db,until}
 return t,nil
}
func(b *Book) convert(next bool,key,old string)error{
 if len([]rune(key))<12{return invalid}
 current,target:="",key
 if b.Encrypted{current,target=key,""}
 if next==b.Encrypted{
  if !next||old==""||old==key{return invalid}
  current,target=old,key
 }
 src,e:=b.connect(current);if e!=nil{return e}
 defer src.Close()
 // No other process may open this data directory. Rewrite into a fresh sibling
 // and validate it with a new connection before replacing the original.
 b.stop()
 tmp,e:=os.CreateTemp(filepath.Dir(b.file),".convert-*");if e!=nil{return e}
 path:=tmp.Name();tmp.Close();defer os.Remove(path)
 dst,e:=open(path,target);if e!=nil{return e}
 if e=schema(dst);e==nil{e=transferLibrary(src,dst,true)}
 if err:=dst.Close();e==nil{e=err}
 if e!=nil{return e}
 encrypted,e:=detectEncryption(path);if e!=nil||encrypted!=next{return invalid}
 check,e:=open(path,target);if e!=nil{return e}
 var status string
 e=check.QueryRow("PRAGMA integrity_check").Scan(&status)
 if err:=check.Close();e==nil{e=err}
 if e!=nil||status!="ok"{return invalid}
 if e=src.Close();e!=nil{return e}
 for _,suffix:=range []string{"-wal","-shm","-journal"}{
  if _,err:=os.Stat(b.file+suffix);!os.IsNotExist(err){return errInUse}
 }
 if e=os.Rename(path,b.file);e!=nil{return e}
 return nil
}
func(s *Shelf) apply(r bookRequest,lan bool)(any,error){
 if lan&&(r.Op!="list"&&r.Op!="open"||r.Reveal){return nil,invalid}
 if r.Op=="list"{
  out:=[]Book{}
  for _,b:=range s.books{
   if b.Hidden&&!r.Reveal{continue}
   meta:=*b
   if !lan{if st,e:=os.Stat(b.file);e==nil{meta.Bytes=st.Size()}}
   out=append(out,meta)
  }
  return out,nil
 }
 r.Name=strings.TrimSpace(r.Name)
 if r.Op=="create"||r.Op=="edit"{
  if r.Name==""||len([]rune(r.Name))>50||strings.ContainsAny(r.Name,"\x00\r\n"){return nil,invalid}
  for _,b:=range s.books{if (r.Op=="create"||b.ID!=r.ID)&&strings.EqualFold(r.Name,b.Name){return nil,errDuplicate}}
 }
 if r.Op=="create"{
  if r.Encrypted!=(r.Password!=""){return nil,invalid}
  b,e:=s.entry(bookLabel{ID:randomKey(16),Name:r.Name,Hidden:r.Hidden});if e!=nil{return nil,e}
  if e=b.create(r.Password);e!=nil{return nil,e}
  b.Encrypted=r.Encrypted;b.paths()
  s.books=append(s.books,b)
  if e=s.save();e!=nil{s.books=s.books[:len(s.books)-1];os.Remove(b.file);return nil,e}
  if e=b.startBackground();e!=nil{return nil,e}
  return b,nil
 }
 b:=s.find(r.ID);if b==nil||b.Hidden&&!r.Reveal{return nil,invalid}
 if b.Busy||b.Unavailable{return nil,errInUse}
 l:=b.app;l.Lock();defer l.Unlock()
 if r.Op=="open"{
  if b.Archived{return nil,invalid}
  t,e:=b.enter(r.Password,lan);if e!=nil{return nil,e}
  return map[string]any{"Book":b,"Token":t},nil
 }
 if l.worker!=""||l.cancel!=nil||l.running!=nil||len(l.extensionJobs)>0{return nil,errInUse}
 switch r.Op{
 case "encrypt":
  // The per-library mutex protects the rewrite. Other libraries remain usable.
  b.Busy=true
  s.Unlock()
  err:=b.convert(r.Encrypted,r.Password,r.OldPassword)
  s.Lock()
  b.Busy=false
  if err==nil{b.Encrypted=r.Encrypted;b.paths()}
  if l.public==nil{if e:=b.startBackground();e!=nil{b.Unavailable=true;return nil,e}}
  if err!=nil{return nil,err}
 case "edit":
  if b.Encrypted{
   check,e:=b.connect(r.Password);if e!=nil{return nil,e};check.Close()
  }
  prev:=make([]bookLabel,len(s.books))
  for i,x:=range s.books{prev[i]=x.bookLabel}
  b.Name=r.Name;b.Hidden=r.Hidden||r.Archived;b.Archived=r.Archived
  b.Startup=r.Startup&&!b.Hidden
  if b.Startup{for _,x:=range s.books{if x!=b{x.Startup=false}}}
  if e:=s.save();e!=nil{for i,x:=range s.books{x.bookLabel=prev[i]};return nil,e}
  b.stop()
  if e:=b.startBackground();e!=nil{return nil,e}
 default:return nil,invalid
 }
 return b,nil
}
func(s *Shelf) manage(w http.ResponseWriter,r *http.Request){
 origin:="http://";if r.TLS!=nil{origin="https://"}
 if r.Method!="POST"||r.Header.Get("Origin")!=origin+r.Host||r.Header.Get("Content-Type")!="application/json"{w.WriteHeader(403);return}
 raw,e:=limited(r.Body,8192);var in bookRequest
 if e!=nil||strictJSON(raw,&in)!=nil{w.WriteHeader(400);return}
 s.Lock();defer s.Unlock()
 w.Header().Set("Content-Type","application/json")
 result,e:=s.apply(in,r.TLS!=nil)
 if e!=nil{
  code:="invalid"
  switch e{case errInUse:code="busy";case errCredentials:code="password";case errDuplicate:code="duplicate"}
  w.WriteHeader(409);json.NewEncoder(w).Encode(map[string]string{"code":code});return
 }
 json.NewEncoder(w).Encode(result)
}
func(s *Shelf) route(w http.ResponseWriter,r *http.Request){
 id,_,ok:=strings.Cut(r.Header.Get("X-Session"),".")
 s.Lock();b:=s.find(id);s.Unlock()
 if !ok||b==nil{w.WriteHeader(403);return}
 b.app.api(w,r)
}
func(s *Shelf) capture(w http.ResponseWriter,r *http.Request){
 s.Lock();defer s.Unlock()
 b:=s.find("public")
 if b==nil||b.Busy||b.Encrypted||b.Hidden||b.app.public==nil{w.WriteHeader(403);return}
 b.app.capture(w,r)
}
func(s *Shelf) tick(){
 s.Lock()
 var list []*Book
 for _,b:=range s.books{if !b.Busy&&!b.Unavailable{list=append(list,b)}}
 s.Unlock()
 for _,b:=range list{b.app.expire();b.app.pollHarvest()}
}
