package main

import (
 "crypto/rand"
 "database/sql"
 _ "embed"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "net"
 "net/http"
 "os"
 "path/filepath"
 "sync"
 "time"
 "strings"
)

//go:embed index.html
var page string
//go:embed vue.global.prod.js
var vue string

const idle=10*time.Minute
type Session struct{ db *sql.DB; until time.Time }
type Library struct{
 sync.Mutex
 folder string
 public *sql.DB
 sessions map[string]Session
}
type Item struct{
 ID int64
 Title, Tags, Note string
 Related int64
 Private bool
}
type Request struct{
 Op, Password, Query string
 Item Item
}
func schema(db *sql.DB) error{
 _,err:=db.Exec(`CREATE TABLE IF NOT EXISTS items(
 id INTEGER PRIMARY KEY, title TEXT NOT NULL, tags TEXT NOT NULL, note TEXT NOT NULL,
 related INTEGER REFERENCES items(id));
 CREATE VIRTUAL TABLE IF NOT EXISTS idx USING fts5(title,tags,note);
 CREATE TRIGGER IF NOT EXISTS insert_idx AFTER INSERT ON items BEGIN
 INSERT INTO idx(rowid,title,tags,note) VALUES(new.id,new.title,new.tags,new.note); END;`)
 return err
}
func newLibrary(folder string)(*Library,error){
 db,e:=open(filepath.Join(folder,"public.db"),"")
 if e!=nil{return nil,e}
 if e=schema(db);e!=nil{db.Close();return nil,e}
 return &Library{folder:folder,public:db,sessions:map[string]Session{}},nil
}
func(l *Library) lock(token string){
 if s,ok:=l.sessions[token];ok{delete(l.sessions,token);s.db.Close()}
}
func(l *Library) expire(){
 l.Lock();defer l.Unlock()
 for k,s:=range l.sessions{if !time.Now().Before(s.until){l.lock(k)}}
}
func(l *Library) unlock(password string,create bool)(string,error){
 if len([]rune(password))<12{return "",errors.New("short")}
 path:=filepath.Join(l.folder,"store.db")
 if create{
  f,e:=os.OpenFile(path,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
  if e!=nil{return "",e};f.Close()
 }else if st,e:=os.Stat(path);e!=nil||st.Size()==0{return "",errors.New("unavailable")}
 db,e:=open(path,password)
 if e!=nil{return "",e}
 var v string
 if db.QueryRow("PRAGMA cipher_version").Scan(&v)!=nil||!strings.HasPrefix(v,"4.22."){db.Close();return "",errors.New("cipher")}
 if create{e=schema(db)}else{var n int;e=db.QueryRow("SELECT count(*) FROM items").Scan(&n)}
 if e!=nil{db.Close();return "",e}
 var b [32]byte
 if _,e=rand.Read(b[:]);e!=nil{db.Close();return "",e}
 token:=hex.EncodeToString(b[:])
 l.sessions[token]=Session{db,time.Now().Add(idle)}
 return token,nil
}
func list(db *sql.DB,private bool,q string)([]Item,error){
 rows,e:=db.Query(`SELECT id,title,tags,note,coalesce(related,0) FROM items
 WHERE instr(lower(title||' '||tags||' '||note),lower(?))>0 ORDER BY id DESC LIMIT 100`,q)
 if e!=nil{return nil,e}
 defer rows.Close()
 out:=[]Item{}
 for rows.Next(){i:=Item{Private:private};if e=rows.Scan(&i.ID,&i.Title,&i.Tags,&i.Note,&i.Related);e!=nil{return nil,e};out=append(out,i)}
 return out,rows.Err()
}
func(l *Library) api(w http.ResponseWriter,r *http.Request){
 var req Request
 if r.Method!="POST"||r.Header.Get("Origin")!="http://"+r.Host||r.Header.Get("Content-Type")!="application/json"||json.NewDecoder(http.MaxBytesReader(w,r.Body,65536)).Decode(&req)!=nil{w.WriteHeader(400);return}
 l.Lock();defer l.Unlock()
 t:=r.Header.Get("X-Session")
 s,ok:=l.sessions[t]
 if ok&&!time.Now().Before(s.until){l.lock(t);ok=false}
 fail:=func(){w.WriteHeader(403)}
 if req.Op=="lock"{l.lock(t);w.WriteHeader(204);return}
 if req.Op=="unlock"||req.Op=="create"{
  token,e:=l.unlock(req.Password,req.Op=="create")
  if e!=nil{fail();return}
  l.lock(t);json.NewEncoder(w).Encode(token);return
 }
 if t!=""&&!ok{fail();return}
 if ok{s.until=time.Now().Add(idle);l.sessions[t]=s}
 if req.Op=="add"{
  i:=req.Item
  db:=l.public
  if i.Private{if !ok{fail();return};db=s.db}
  if strings.TrimSpace(i.Title)==""{fail();return}
  if i.Related!=0{var id int64;if db.QueryRow("SELECT id FROM items WHERE id=?",i.Related).Scan(&id)!=nil{fail();return}}
  if _,e:=db.Exec("INSERT INTO items(title,tags,note,related) VALUES(?,?,?,NULLIF(?,0))",i.Title,i.Tags,i.Note,i.Related);e!=nil{fail();return}
  w.WriteHeader(204);return
 }
 if req.Op!="list"{fail();return}
 items,e:=list(l.public,false,req.Query)
 if e!=nil{fail();return}
 if ok{extra,e:=list(s.db,true,req.Query);if e!=nil{fail();return};items=append(extra,items...)}
 json.NewEncoder(w).Encode(items)
}
func main(){
 if len(os.Args)==2&&os.Args[1]=="--probe"{selfTest();return}
 dir,e:=os.UserConfigDir();if e!=nil{panic(e)}
 dir=filepath.Join(dir,"KollectionPreview")
 if os.MkdirAll(dir,0700)!=nil{panic("cannot create storage")}
 l,e:=newLibrary(dir);if e!=nil{panic("cannot open library")}
 ln,e:=net.Listen("tcp4","127.0.0.1:0");if e!=nil{panic("cannot listen")}
 host:=ln.Addr().String()
 fmt.Println("Kollection preview   http://"+host)
 go func(){for range time.Tick(time.Second){l.expire()}}()
 server:=http.Server{ReadTimeout:10*time.Second,WriteTimeout:15*time.Second,Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("Content-Security-Policy","default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
  if r.Host!=host{w.WriteHeader(403);return}
  switch r.URL.Path{
  case "/":w.Header().Set("Content-Type","text/html; charset=utf-8");fmt.Fprint(w,page)
  case "/vue.js":w.Header().Set("Content-Type","text/javascript");fmt.Fprint(w,vue)
  case "/api":w.Header().Set("Content-Type","application/json");l.api(w,r)
  default:w.WriteHeader(404)
  }
 })}
 if server.Serve(ln)!=nil{panic("server stopped")}
}
