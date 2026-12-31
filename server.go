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

    "strings"
)

//go:embed webdist
var web embed.FS
var version="dev"
const idle=10*time.Minute
var invalid=errors.New("invalid")

type Session struct{ lan bool; db *sql.DB; until time.Time }
type Library struct{
    flow *execution
    sync.Mutex
    book *Book
    sessions map[string]Session
    streams map[chan event]string
    leases map[string]*lease
    running map[string]*instance
    logs map[string][]logEntry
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
    d.UseNumber()
    if d.Decode(out)!=nil||d.Decode(new(any))!=io.EOF{return invalid}
    return nil
}
func(l *Library) lock(token string){
    if l.flow!=nil&&l.flow.owner==token{l.endFlow("cancelled","会话已关闭")}
    for key,v:=range l.leases{if v.owner==token{l.revoke(key)}}
    l.closeStreams(token)
    if s,ok:=l.sessions[token];ok{delete(l.sessions,token);s.db.Close()}
    if len(l.sessions)==0{l.logs=nil}
}
func(l *Library) expire(){
    l.Lock()
    defer l.Unlock()
    for k,s:=range l.sessions{if !time.Now().Before(s.until){l.lock(k)}}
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
 defaults,e:=fs.Sub(web,"webdist");if e!=nil{panic(e)}
 ui,e:=openWeb(exe,defaults);if e!=nil{panic(fmt.Errorf("无法打开程序目录下的 web 文件夹: %w",e))}
 defer ui.Close()
 if e=os.MkdirAll(dir,0700);e!=nil{panic(fmt.Errorf("无法创建数据目录 %q，请将程序放到可写位置或指定 KOLLECTION_DATA_DIR: %w",dir,e))}
 shelf,e:=openShelf(dir);if e!=nil{panic(fmt.Errorf("无法打开收藏库目录 %q，请检查是否重复启动、目录权限和可用空间: %w",dir,e))}
 defer shelf.close()
 ln,e:=net.Listen("tcp4","127.0.0.1:5279");if e!=nil{ln,e=net.Listen("tcp4","127.0.0.1:0")};if e!=nil{panic("cannot listen")}
 host:=ln.Addr().String()
 launchURL:="http://"+host+"/#desktop="+shelf.desktopKey
 if len(os.Args)>1&&os.Args[1]=="--headless"{fmt.Println("Kollection "+version+"   "+launchURL)}
 go func(){for range time.Tick(time.Second){shelf.tick()}}()
 server:=http.Server{ReadTimeout:10*time.Second,WriteTimeout:10*time.Minute,Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("Content-Security-Policy","default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
  if r.TLS==nil&&r.Host!=host{w.WriteHeader(403);return}
  if strings.HasPrefix(r.URL.Path,"/api/"){shelf.v1(w,r);return}
  ui.ServeHTTP(w,r)
 })}
 if len(os.Args)<2||os.Args[1]!="--headless"{go desktop(&server,launchURL,len(os.Args)<2||os.Args[1]!="--tray")}
 if e:=server.Serve(ln);e!=nil&&e!=http.ErrServerClosed{panic("server stopped")}
}
