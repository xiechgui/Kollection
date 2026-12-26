package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "io"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "time"
)

type Provider struct{
 Name,URL,Cover string
 Map map[string]string
}
type SourceReply struct{
 Body,Format,Name string
 Map map[string]string
}
var providerID=regexp.MustCompile("^[a-zA-Z0-9_-]{1,48}$")
var validCode=regexp.MustCompile("^[A-Za-z0-9]{2,20}-[0-9]{3,6}$")
func provider(name string)(Provider,error){
 var p Provider
 if name=="javbus"{return Provider{Name:name,URL:"https://www.javbus.com/{code}"},nil}
 if name=="fanza"{
  a,b:=os.Getenv("KOLLECTION_DMM_API_ID"),os.Getenv("KOLLECTION_DMM_AFFILIATE_ID")
  if a==""||b==""{return p,invalid}
  q:=url.Values{"api_id":{a},"affiliate_id":{b},"site":{"FANZA"},"service":{"digital"},"floor":{"videoa"},"hits":{"20"},"output":{"json"}}
  p.URL="https://api.dmm.com/affiliate/v3/ItemList?"+q.Encode()+"&keyword={code}"
  return p,nil
 }
 exe,e:=os.Executable();if e!=nil||!providerID.MatchString(name){return p,invalid}
 raw,e:=os.ReadFile(filepath.Join(filepath.Dir(exe),"plugins",name+".json"))
 if e!=nil||len(raw)>32768||json.Unmarshal(raw,&p)!=nil{return p,invalid}
 return p,nil
}
func limited(r io.Reader,limit int64)([]byte,error){
 b,e:=io.ReadAll(io.LimitReader(r,limit+1));if e!=nil||len(b)==0||int64(len(b))>limit{return nil,invalid};return b,nil
}
func remote(ctx context.Context,tmpl,code string,limit int64)([]byte,error){
 if !validCode.MatchString(code)||!strings.Contains(tmpl,"{code}"){return nil,invalid}
 u,e:=url.Parse(strings.ReplaceAll(tmpl,"{code}",url.PathEscape(code)))
 if e!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||strings.Contains(strings.ToLower(u.Hostname()),strings.ToLower(code)){return nil,invalid}
 req,e:=http.NewRequestWithContext(ctx,"GET",u.String(),nil);if e!=nil{return nil,invalid}
 client:=http.Client{Timeout:12*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 res,e:=client.Do(req);if e!=nil{return nil,e};defer res.Body.Close()
 if res.StatusCode!=200{return nil,invalid}
 return limited(res.Body,limit)
}
func sidecar(path string,suffixes []string,limit int64)([]byte,string,error){
 for d:=filepath.Dir(path);len(d)>3;d=filepath.Dir(d){
  if skip,e:=reparse(d);e!=nil||skip||filepath.Dir(d)==d{return nil,"",invalid}
 }
 for _,suffix:=range suffixes{
  name:=filepath.Join(filepath.Dir(path),suffix)
  if strings.HasPrefix(suffix,"."){name=strings.TrimSuffix(path,filepath.Ext(path))+suffix}
  if skip,e:=reparse(name);e!=nil||skip{continue}
  st,e:=os.Stat(name);if e!=nil||!st.Mode().IsRegular()||st.Size()>limit{continue}
  file,e:=os.Open(name);if e!=nil{continue}
  data,e:=limited(file,limit);file.Close()
  if e==nil{return data,filepath.Ext(name),nil}
 }
 return nil,"",invalid
}
func sourceFile(db *sql.DB,id int64)(string,string,error){
 var path,code string
 e:=db.QueryRow(`SELECT v.path,coalesce(g.code,'') FROM videos v JOIN roots r ON r.path=v.root LEFT JOIN groups_media g ON g.item=v.item
 WHERE v.item=? AND v.missing=0 AND r.offline=0 ORDER BY v.path LIMIT 1`,id).Scan(&path,&code)
 return path,code,e
}
func(l *Library) metadata(t string,r Request)(SourceReply,error){
 s:=l.sessions[t]
 path,code,e:=sourceFile(s.db,r.Item.ID);if e!=nil{return SourceReply{},e}
 var result SourceReply
 var data []byte
 if r.Provider==""{
  data,result.Format,e=sidecar(path,[]string{".nfo",".json","movie.nfo","movie.json"},512<<10)
  result.Name="本地"+result.Format
 }else{
  var p Provider;var err error;if !strings.HasPrefix(r.Provider,"py:"){p,err=provider(r.Provider)};if err!=nil{return result,err}
  if code!=r.Code{return result,invalid}
  result.Name=r.Provider;result.Format=".json";if r.Provider=="fanza"{result.Format="fanza:"+code};if r.Provider=="javbus"{result.Format="javbus:"+code};result.Map=p.Map
  l.Unlock()
  if strings.HasPrefix(r.Provider,"py:"){data,e=pythonSource(r.Provider,code)}else{data,e=remote(context.Background(),p.URL,code,512<<10)}
  l.Lock()
  if current,ok:=l.sessions[t];!ok||!time.Now().Before(current.until){return result,invalid}
 }
 result.Body=string(data)
 return result,e
}

type Plugin struct{Name,Host string;Ready,Disabled bool}
func plugins(db *sql.DB)[]Plugin{
 names:=[]string{"javbus","fanza"}
 exe,_:=os.Executable()
 files,_:=os.ReadDir(filepath.Join(filepath.Dir(exe),"plugins"))
 for _,v:=range files{
  name:=strings.TrimSuffix(v.Name(),".json")
  if !v.IsDir()&&name!=v.Name()&&providerID.MatchString(name)&&name!="javbus"&&name!="fanza"{names=append(names,name)}
 }
 out:=[]Plugin{}
 if dir:=os.Getenv("KOLLECTION_PY_DIR");filepath.IsAbs(dir){
  entries,_:=os.ReadDir(dir)
  for _,entry:=range entries{v:=strings.TrimSuffix(entry.Name(),".py");if !entry.IsDir()&&v!=entry.Name()&&providerID.MatchString(v){
   name:="py:"+v;out=append(out,Plugin{Name:name,Host:"本机 Python",Ready:filepath.IsAbs(os.Getenv("KOLLECTION_PYTHON")),Disabled:!enabled(db,name)})
  }}
 }
 for _,name:=range names{
  cfg,e:=provider(name)
  p:=Plugin{Name:name}
  if u,err:=url.Parse(cfg.URL);e==nil&&err==nil&&u.Scheme=="https"&&u.Hostname()!=""&&strings.Contains(cfg.URL,"{code}"){p.Ready=true;p.Host=u.Hostname()}
  p.Disabled=!enabled(db,name)
  out=append(out,p)
 }
 return out
}
func enabled(db *sql.DB,name string)bool{
 var n int
 return db.QueryRow("SELECT count(*) FROM disabled WHERE name=? COLLATE NOCASE",name).Scan(&n)==nil&&n==0
}
