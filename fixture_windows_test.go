package main

import("path/filepath";"os";"errors";"time";"strings";"crypto/rand";"encoding/hex")

// Fixtures for old on-disk formats. Production opens libraries through Shelf only.
func newLibrary(folder string)(*Library,error){
 db,e:=open(filepath.Join(folder,"public.db"),"")
 if e!=nil{return nil,e}
 if e=schema(db);e!=nil{db.Close();return nil,e}
 b:=&Book{bookLabel:bookLabel{ID:"public"},file:filepath.Join(folder,"public.db")};b.paths()
 return &Library{book:b,folder:folder,public:db,sessions:map[string]Session{"plain":{false,db,time.Now().Add(time.Hour)}}},nil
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
 if !create{var n int;e=db.QueryRow("SELECT count(*) FROM items").Scan(&n)};if e==nil{e=schema(db)}
 if e!=nil{db.Close();return "",e}
 if l.worker==""&&l.cancel==nil{reconnect(db)}
 var b [32]byte
 if _,e=rand.Read(b[:]);e!=nil{db.Close();return "",e}
 token:=hex.EncodeToString(b[:])
 l.sessions[token]=Session{false,db,time.Now().Add(idle)}
 return token,nil
}
