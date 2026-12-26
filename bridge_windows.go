package main

import (
 "archive/zip"
 "crypto/rand"
 "encoding/hex"
 "encoding/json"
 "io/fs"
 "net/http"
 "strings"
 "time"
)

type pairing struct{
 code,token,origin string
 until,expires time.Time
}
func randomKey(n int)string{
 b:=make([]byte,n)
 if _,e:=rand.Read(b);e!=nil{panic(e)}
 return hex.EncodeToString(b)
}
func (l *Library) pairingAPI(w http.ResponseWriter,r Request){
 b:=&l.bridge
 switch r.Kind{
 case "start":b.code=randomKey(8);b.until=time.Now().Add(2*time.Minute)
 case "off":*b=pairing{}
 }
 data:=map[string]any{"Connected":b.token!=""&&time.Now().Before(b.expires)}
 if r.Kind=="start"{data["Code"]=b.code}
 json.NewEncoder(w).Encode(data)
}
// No X-Session accepted. This endpoint only ever uses the public store.
func(l *Library) capture(w http.ResponseWriter,r *http.Request){
 origin:=r.Header.Get("Origin")
 if r.TLS!=nil||r.Method!="POST"||r.Header.Get("Content-Type")!="application/json"||
  (!strings.HasPrefix(origin,"chrome-extension://")&&!strings.HasPrefix(origin,"moz-extension://"))||
  r.Header.Get("X-Session")!=""{w.WriteHeader(403);return}
 var in struct{Op,Code,URL,Title string}
 raw,e:=limited(r.Body,16384)
 if e!=nil||strictJSON(raw,&in)!=nil{w.WriteHeader(400);return}
 l.Lock();defer l.Unlock()
 b:=&l.bridge
 deny:=func(){w.WriteHeader(403)}
 reply:=func(v any){w.Header().Set("Content-Type","application/json");json.NewEncoder(w).Encode(v)}
 if in.Op=="pair"{
  if b.code==""||in.Code!=b.code||!time.Now().Before(b.until){deny();return}
  *b=pairing{origin:origin,token:randomKey(32),expires:time.Now().Add(24*time.Hour)}
  reply(map[string]string{"token":b.token});return
 }
 if b.token==""||origin!=b.origin||r.Header.Get("Authorization")!="Bearer "+b.token||!time.Now().Before(b.expires){deny();return}
 hit,e:=findWeb(l.public,in.URL)
 if e!=nil||len(in.Title)>1024{w.WriteHeader(400);return}
 if in.Op=="lookup"||hit.ID!=0{reply(map[string]any{"exists":hit.ID!=0,"trash":hit.Trashed});return}
 job:=Harvest{URL:in.URL,Title:strings.TrimSpace(in.Title)}
 if job.Title==""{job.Title=in.URL}
 switch in.Op{
 case "save":
  if _,e=storeWork(l.public,job,nil,0);e!=nil{w.WriteHeader(409);return}
  reply(map[string]bool{"saved":true})
 case "download":
  job.Media=in.URL
  if _,e=enqueue(l.public,job);e!=nil{w.WriteHeader(409);return}
  reply(map[string]bool{"queued":true})
 default:w.WriteHeader(400)
 }
}
func browserZip(w http.ResponseWriter){
 w.Header().Set("Content-Type","application/zip")
 w.Header().Set("Content-Disposition","attachment; filename=Kollection-browser-v1.zip")
 z:=zip.NewWriter(w);defer z.Close()
 fs.WalkDir(extensionKit,"plugin-kit/browser",func(path string,d fs.DirEntry,e error)error{
  if e==nil&&!d.IsDir(){
   b,err:=extensionKit.ReadFile(path);if err!=nil{return err}
   f,err:=z.Create(strings.TrimPrefix(path,"plugin-kit/browser/"));if err!=nil{return err}
   _,err=f.Write(b);return err
  }
  return e
 })
}
