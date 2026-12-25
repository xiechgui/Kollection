package main
import(
 "crypto/sha256"
 "crypto/subtle"
 "crypto/tls"
 "fmt"
 "net"
 "net/http"
 "os"
 "time"
)
func lanHandler(host,pass string,next http.Handler)http.Handler{
 expected:=sha256.Sum256([]byte(pass))
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  ip,_,err:=net.SplitHostPort(r.RemoteAddr)
  if err!=nil||r.TLS==nil||r.Host!=host||!net.ParseIP(ip).IsPrivate(){w.WriteHeader(403);return}
  user,pw,ok:=r.BasicAuth();given:=sha256.Sum256([]byte(pw))
  if !ok||user!="kollection"||len(pass)<16||subtle.ConstantTimeCompare(given[:],expected[:])!=1{
   w.Header().Set("WWW-Authenticate",`Basic realm="Kollection", charset="UTF-8"`);w.WriteHeader(401);return
  }
  next.ServeHTTP(w,r)
 })
}
func serveLAN(handler http.Handler){
 addr:=os.Getenv("KOLLECTION_LAN_ADDR");if addr==""{return}
 cert,key,pass:=os.Getenv("KOLLECTION_TLS_CERT"),os.Getenv("KOLLECTION_TLS_KEY"),os.Getenv("KOLLECTION_LAN_PASSWORD")
 ip,port,e:=net.SplitHostPort(addr)
 if e!=nil||!net.ParseIP(ip).IsPrivate()||port==""||port=="0"||len(pass)<16||cert==""||key==""{fmt.Println("LAN disabled: invalid configuration");return}
 pair,e:=tls.LoadX509KeyPair(cert,key);if e!=nil{fmt.Println("LAN disabled: certificate error");return}
 ln,e:=net.Listen("tcp",addr);if e!=nil{fmt.Println("LAN unavailable");return}
 s:=&http.Server{Handler:lanHandler(addr,pass,handler),ReadTimeout:12*time.Second,WriteTimeout:30*time.Second,IdleTimeout:90*time.Second,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS12,Certificates:[]tls.Certificate{pair}}}
 fmt.Println("LAN https://"+addr)
 go s.ServeTLS(ln,"","")
}
func readOnly(r Request)bool{
 switch r.Op{
 case "list","detail","cover","picture","asset","stats","lock","unlock":return true
 case "frame":return r.Kind=="read"
 }
 return false
}
