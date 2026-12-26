package main

import (
    "bytes"
    "crypto/rand"
    "database/sql"
    "embed"
    "encoding/hex"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "io/fs"
    "net"
    "net/http"
    "os"
    "path/filepath"
    "sync"
    "time"

    "github.com/xiechgui/Kollection/internal/catalog"
)

//go:embed webdist
var web embed.FS
var version="dev"
const idle=10*time.Minute
var invalid=errors.New("invalid")

type Session struct{ lan bool; db *sql.DB; until time.Time }
type Library struct{
    sync.Mutex
    book *Book
    sessions map[string]Session
}

func randomKey(n int)string{
    b:=make([]byte,n)
    rand.Read(b)
    return hex.EncodeToString(b)
}
func limited(r io.Reader,n int64)([]byte,error){
    data,e:=io.ReadAll(io.LimitReader(r,n+1))
    if int64(len(data))>n{return nil,invalid}
    return data,e
}
func strictJSON(raw []byte,out any)error{
    d:=json.NewDecoder(bytes.NewReader(raw))
    d.DisallowUnknownFields()
    if d.Decode(out)!=nil||d.Decode(new(any))!=io.EOF{return invalid}
    return nil
}
func(l *Library) lock(token string){
    if s,ok:=l.sessions[token];ok{delete(l.sessions,token);s.db.Close()}
}
func(l *Library) expire(){
    l.Lock()
    defer l.Unlock()
    for k,s:=range l.sessions{if !time.Now().Before(s.until){l.lock(k)}}
}
func(l *Library) api(w http.ResponseWriter,r *http.Request){
    if r.Method!="POST"||r.Header.Get("Origin")!="http://"+r.Host||r.Header.Get("Content-Type")!="application/json"{
        w.WriteHeader(403)
        return
    }
    var cmd catalog.Command
    raw,e:=limited(r.Body,2<<20)
    if e!=nil||strictJSON(raw,&cmd)!=nil{w.WriteHeader(400);return}
    l.Lock()
    defer l.Unlock()
    token:=r.Header.Get("X-Session")
    session,ok:=l.sessions[token]
    if !ok||!time.Now().Before(session.until){
        l.lock(token)
        w.WriteHeader(403)
        return
    }
    if cmd.Op=="lock"{l.lock(token);w.WriteHeader(204);return}
    session.until=time.Now().Add(idle)
    if !l.book.Hidden&&!l.book.Encrypted{session.until=time.Now().Add(24*time.Hour)}
    l.sessions[token]=session
    result,err:=catalog.Apply(session.db,cmd)
    if err!=nil{
        msg:="数据库操作失败，未提交更改"
        var p catalog.Problem
        if errors.As(err,&p){msg=p.Error()}
        w.WriteHeader(409)
        json.NewEncoder(w).Encode(map[string]string{"message":msg})
        return
    }
    json.NewEncoder(w).Encode(result)
}
// Resolve portable storage from the executable, never the shortcut's working directory.
func dataFolder(exe,override string)(string,error){
 if override!=""{
  if !filepath.IsAbs(override){return "",errors.New("KOLLECTION_DATA_DIR 必须使用绝对路径")}
  return filepath.Clean(override),nil
 }
 if !filepath.IsAbs(exe){return "",invalid}
 return filepath.Join(filepath.Dir(exe),"data"),nil
}
func main(){
 if len(os.Args)==2&&os.Args[1]=="--version"{fmt.Println(version);return}
 if len(os.Args)==2&&os.Args[1]=="--probe"{selfTest();return}
 exe,e:=os.Executable();if e!=nil{panic(e)}
 dir,e:=dataFolder(exe,os.Getenv("KOLLECTION_DATA_DIR"));if e!=nil{panic(e)}
 dir=filepath.Join(dir,"v1")
 assets,e:=fs.Sub(web,"webdist");if e!=nil{panic(e)}
 ui:=http.FileServerFS(assets)
 if e=os.MkdirAll(dir,0700);e!=nil{panic(fmt.Errorf("无法创建数据目录 %q，请将程序放到可写位置或指定 KOLLECTION_DATA_DIR: %w",dir,e))}
 shelf,e:=openShelf(dir);if e!=nil{panic(fmt.Errorf("无法打开收藏库目录 %q，请检查是否重复启动、目录权限和可用空间: %w",dir,e))}
 defer shelf.close()
 ln,e:=net.Listen("tcp4","127.0.0.1:5279");if e!=nil{ln,e=net.Listen("tcp4","127.0.0.1:0")};if e!=nil{panic("cannot listen")}
 host:=ln.Addr().String()
 fmt.Println("Kollection "+version+"   http://"+host)
 go func(){for range time.Tick(time.Second){shelf.tick()}}()
 server:=http.Server{ReadTimeout:10*time.Second,WriteTimeout:10*time.Minute,Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("Content-Security-Policy","default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
  if r.TLS==nil&&r.Host!=host{w.WriteHeader(403);return}
  switch r.URL.Path{
  case "/libraries":shelf.manage(w,r)
  case "/api":w.Header().Set("Content-Type","application/json");shelf.route(w,r)
  default:ui.ServeHTTP(w,r)
  }
 })}
 if len(os.Args)<2||os.Args[1]!="--headless"{go desktop(&server,"http://"+host,len(os.Args)<2||os.Args[1]!="--tray")}
 if e:=server.Serve(ln);e!=nil&&e!=http.ErrServerClosed{panic("server stopped")}
}
