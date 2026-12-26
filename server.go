package main

import (
 "crypto/rand"
 "context"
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

var version="dev"
const idle=10*time.Minute
type Session struct{ lan bool; db *sql.DB; until time.Time }
type Library struct{
 book *Book
 bridge pairing
 running *flight
 privateFirst bool
 sync.Mutex
 cancel context.CancelFunc
 selections map[string][]Selection
 worker string
 owner string
 folder string
 public *sql.DB
 extensionJobs map[*extensionJob]bool
 sessions map[string]Session
}
type Personal struct{Rating int;Favorite bool;State string;History []string}
type Item struct{
 External []WebID
 View *TagView
 Derived []Field
 Storage string
 Display *Presentation
 Assets []Asset
 Profile Personal
 ID int64
 Title, Tags, Note string
 Rev int64
 Fields []Field
 Cast []string
 Links []Link
 Videos []Video
 Related int64
 PictureBytes int64
 HasCover bool
 Private bool
}
type Request struct{
 View *TagView
 Change Change
 Rule Rule
 Template *Blueprint
 Files []Asset
 Public bool // explicit public scope for reads, navigation and preferences
 Bin bool
 PrivateOnly bool
 Image []byte
 Sort int
 Asc bool
 All bool
 Kind string
 Snapshot,SnapshotPassword string
 Selected []Selection
 AddTags,RemoveTags,Key,Value,Note string
 Replace bool
 Criteria Criteria
 Wall bool
 Aliases []string
 Other,OtherRev int64
 Focus int64
 Actor int64
 Cursor,VideoID int64
 Provider,Code string
 Root string
 Op, Password, Query, Tag string
 Offset int
 Item Item
}
func schema(db *sql.DB) error{
 _,err:=db.Exec(`CREATE TABLE IF NOT EXISTS items(
 id INTEGER PRIMARY KEY, title TEXT NOT NULL, tags TEXT NOT NULL, note TEXT NOT NULL,
 related INTEGER REFERENCES items(id));
 CREATE VIRTUAL TABLE IF NOT EXISTS idx USING fts5(title,tags,note);
 CREATE TRIGGER IF NOT EXISTS insert_idx AFTER INSERT ON items BEGIN
 INSERT INTO idx(rowid,title,tags,note) VALUES(new.id,new.title,new.tags,new.note); END;`)
 if err!=nil{return err};if err=upgrade(db);err!=nil{return err};_,err=db.Exec(mediaDDL+"\n"+extensionDDL+";"+harvestDDL+";"+templateChoiceDDL+";"+draftDDL);if err!=nil{return err};return setupWeb(db)
}
func newLibrary(folder string)(*Library,error){
 db,e:=open(filepath.Join(folder,"public.db"),"")
 if e!=nil{return nil,e}
 if e=schema(db);e!=nil{db.Close();return nil,e}
 return &Library{folder:folder,public:db,sessions:map[string]Session{}},nil
}
func(l *Library) lock(token string){
 if j:=l.running;j!=nil&&j.token==token&&token!=""{l.stopHarvest(j.db,j.id,"")}
 for j:=range l.extensionJobs{if j.token==token&&token!=""{j.cancel()}}
 delete(l.selections,token)
 if l.worker==token{l.worker=""}
 if l.owner==token&&l.cancel!=nil{l.cancel()}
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
 if !create{var n int;e=db.QueryRow("SELECT count(*) FROM items").Scan(&n)};if e==nil{e=schema(db)}
 if e!=nil{db.Close();return "",e}
 if l.worker==""&&l.cancel==nil{reconnect(db)}
 var b [32]byte
 if _,e=rand.Read(b[:]);e!=nil{db.Close();return "",e}
 token:=hex.EncodeToString(b[:])
 l.sessions[token]=Session{false,db,time.Now().Add(idle)}
 return token,nil
}
func(l *Library) api(w http.ResponseWriter,r *http.Request){
 var req Request
 origin:="http://";if r.TLS!=nil{origin="https://"}
 limit:=int64(2<<20)
 if r.Header.Get("X-Avatar")=="1"{limit=6<<20}
 if r.Header.Get("X-Picture")=="1"{limit=19<<20}
 if r.Header.Get("X-Files")=="1"&&r.TLS==nil{limit=84<<20}
 if r.Method!="POST"||r.Header.Get("Origin")!=origin+r.Host||r.Header.Get("Content-Type")!="application/json"||json.NewDecoder(http.MaxBytesReader(w,r.Body,limit)).Decode(&req)!=nil{w.WriteHeader(400);return}
 if r.TLS!=nil&&!readOnly(req){w.WriteHeader(403);return}
 l.Lock();defer l.Unlock()
 t:=r.Header.Get("X-Session")
 s,ok:=l.sessions[t]
 if ok&&s.lan!=(r.TLS!=nil){w.WriteHeader(403);return}
 if ok&&!time.Now().Before(s.until){l.lock(t);ok=false}
 fail:=func(){w.WriteHeader(403)}
 if req.Op=="lock"{l.lock(t);w.WriteHeader(204);return}
 if l.book!=nil{
  // Every managed library requires a scoped session, including unencrypted ones.
  if !ok||req.Op=="unlock"||req.Op=="create"||req.Public&&req.Op!="pairing"{fail();return}
  switch req.Op{case "add","edit","discard","recover":if !req.Item.Private{fail();return}}
  if req.Op=="pairing"&&(l.public==nil||l.book.ID!="public"){fail();return}
 }
 if req.Op=="unlock"||req.Op=="create"{
  token,e:=l.unlock(req.Password,req.Op=="create")
  if e!=nil{fail();return}
  if r.TLS!=nil{remote:=l.sessions[token];remote.lan=true;l.sessions[token]=remote}
  l.lock(t);json.NewEncoder(w).Encode(token);return
 }
 if t!=""&&!ok{fail();return}
 if ok&&req.Op!="jobStatus"{
  s.until=time.Now().Add(idle)
  if l.book!=nil&&!l.book.Encrypted&&!l.book.Hidden{s.until=time.Now().Add(24*time.Hour)}
  l.sessions[t]=s
 }
 if req.Op=="discard"||req.Op=="recover"{
  db:=l.public
  if req.Item.Private{if !ok{fail();return};db=s.db}
  if e:=recycle(db,req.Item,req.Op=="discard");e!=nil{w.WriteHeader(409);return}
  w.WriteHeader(204);return
 }
 if req.Op=="saveRule"||req.Op=="removeRule"{
  db:=l.public;if ok{db=s.db}
  name:=strings.TrimSpace(req.Key);if name==""||len(name)>200{fail();return}
  var err error
  if req.Op=="saveRule"{
   data,_:=json.Marshal(map[string]any{"Tag":req.Tag,"Actor":req.Actor,"Query":req.Query,"Criteria":req.Criteria,"Sort":req.Sort,"Asc":req.Asc,"Wall":req.Wall})
   _,err=db.Exec("INSERT OR REPLACE INTO smart VALUES(?,?)",name,string(data))
  }else{_,err=db.Exec("DELETE FROM smart WHERE name=?",name)}
  if err!=nil{fail();return};w.WriteHeader(204);return
 }
 if req.Op=="frame"{if !ok{fail();return};pic,e:=l.frame(t,req);if e!=nil{w.WriteHeader(404);return};w.Header().Set("Content-Type","image/jpeg");w.Write(pic);return}
 if req.Op=="avatar"{
  if !ok||len(req.Image)>4<<20{fail();return}
  var n int;if s.db.QueryRow("SELECT count(*) FROM membership WHERE item=? AND path='人物/演员'",req.Focus).Scan(&n)!=nil||n==0{fail();return}
  pic,e:=thumbnail(req.Image);if e!=nil{fail();return}
  if _,e=s.db.Exec("INSERT OR REPLACE INTO artwork VALUES(?,?)",req.Focus,pic);e!=nil{fail();return};w.WriteHeader(204);return
 }
 // An omitted scope always means private, even when an ID also exists in public.
 var scoped *sql.DB
 if req.Public{scoped=l.public}else if ok{scoped=s.db}
 switch req.Op{
 case "keepAlive":
  if scoped==nil{fail();return};w.WriteHeader(204);return
 case "drafts","draftRead","draftWrite","draftDelete":
  if scoped==nil||r.TLS!=nil{fail();return}
  result,e:=draftAction(scoped,req);if e!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(result);return
 case "extensionList","extensionEnable","extensionRun":
  if scoped==nil{fail();return}
  l.extensionAPI(w,r.Context(),t,scoped,req);return
 case "previewFolder":
  if scoped==nil{fail();return}
  l.Unlock()
  preview,e:=listReferences(r.Context(),req.Root)
  l.Lock()
  if !req.Public{
   current,active:=l.sessions[t]
   if !active||current.db!=scoped||!time.Now().Before(current.until){fail();return}
  }
  if e!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(preview);return
 case "pairing":
  if r.TLS!=nil||!req.Public{fail();return};l.pairingAPI(w,req);return
 case "flows":
  if scoped==nil||r.TLS!=nil{fail();return}
  result,e:=l.flows(scoped,req);if e!=nil{w.WriteHeader(409);return};json.NewEncoder(w).Encode(result);return
 case "lookupWeb":
  if scoped==nil||r.TLS!=nil{fail();return}
  if req.Provider!=""{
   id:=WebID{req.Provider,req.Kind,req.Code};if !id.valid(){w.WriteHeader(400);return}
   hit,e:=lookupID(scoped,id);if e!=nil{w.WriteHeader(409);return};json.NewEncoder(w).Encode(hit);return
  }
  hit,e:=findWeb(scoped,req.Value);if e!=nil{w.WriteHeader(400);return};json.NewEncoder(w).Encode(hit);return
 case "importOne":
  if scoped==nil||req.Item.Private==req.Public{fail();return}
  dup,e:=importOne(scoped,req);if e!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(map[string]bool{"Duplicate":dup});return
 case "saveView":
  if scoped==nil{fail();return}
  if e:=saveView(scoped,req.Tag,req.View);e!=nil{w.WriteHeader(409);return}
  w.WriteHeader(204);return
 case "refactor":
  if scoped==nil{fail();return}
  report,e:=refactor(scoped,req.Change);if e!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(report);return
 case "previewDrop":
  if scoped==nil{fail();return}
  counts,e:=previewDrop(scoped,req.Kind,req.Rule);if e!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(counts);return
 case "catalog","defineTag","defineRole","defineProperty","dropRole","dropTag","dropProperty":
  if scoped==nil{fail();return}
  if req.Op!="catalog"{
   if e:=changeRule(scoped,req.Op,req.Rule);e!=nil{w.WriteHeader(409);return}
  }
  data,e:=catalog(scoped);if e!=nil{fail();return};json.NewEncoder(w).Encode(data);return
 }
 if req.Op=="asset"{
  if scoped==nil{fail();return}
  if err:=sendAsset(w,scoped,req);err!=nil{w.WriteHeader(404)}
  return
 }
 if req.Op=="templateState"||req.Op=="setPreset"||req.Op=="finishSetup"{
  if r.TLS!=nil||scoped==nil{fail();return}
  state,e:=templateState(scoped,req)
  if e!=nil{w.WriteHeader(409);return}
  if req.Public||l.book!=nil{state.DataDir=l.folder;if l.book!=nil{state.DataDir=filepath.Dir(l.book.file);state.BackupDir=l.book.backups}}
  json.NewEncoder(w).Encode(state);return
 }
 if req.Op=="templates"||req.Op=="saveTemplate"||req.Op=="removeTemplate"{
  if scoped==nil{fail();return}
  data,err:=templateAction(scoped,req)
  if err!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(data);return
 }
 if req.Op=="targets"{
  if scoped==nil{fail();return}
  list,e:=findTargets(scoped,req.Focus,req.Query)
  if e!=nil{fail();return}
  json.NewEncoder(w).Encode(list);return
 }
 if req.Op=="picture"||req.Op=="cover"&&req.Public{
  if scoped==nil{fail();return}
  if e:=sendPicture(w,scoped,req);e!=nil{w.WriteHeader(404)}
  return
 }
 if req.Op=="personal"{
  if scoped==nil||saveProfile(scoped,req)!=nil{fail();return};w.WriteHeader(204);return
 }
 if req.Op=="stats"{if !ok{fail();return};o,e:=overview(s.db);if e!=nil{fail();return};json.NewEncoder(w).Encode(o);return}
 if req.Op=="duplicates"{if !ok{fail();return};out,e:=duplicates(s.db);if e!=nil{fail();return};json.NewEncoder(w).Encode(out);return}
 if req.Op=="variant"{if !ok||len(req.Value)>200{fail();return};_,e:=s.db.Exec("INSERT OR REPLACE INTO variants SELECT rowid,? FROM videos WHERE rowid=?",strings.TrimSpace(req.Value),req.VideoID);if e!=nil{fail();return};w.WriteHeader(204);return}
 if req.Op=="drives"{if !ok||l.cancel!=nil||l.worker!=""{fail();return};reconnect(s.db);w.WriteHeader(204);return}
 if strings.HasPrefix(req.Op,"job"){
  if !ok{fail();return};j,e:=l.job(t,req);if e!=nil{w.WriteHeader(409);return};json.NewEncoder(w).Encode(j);return
 }
 if l.worker!=""&&(req.Op=="scan"||req.Op=="analyze"||req.Op=="restore"){w.WriteHeader(409);return}
 if req.Op=="backups"||req.Op=="backup"||req.Op=="restore"{
  names,e:=l.backups(t,req);if e!=nil{w.WriteHeader(409);return}
  json.NewEncoder(w).Encode(names);return
 }
 if req.Op=="plugins"||req.Op=="toggle"{
  if !ok{fail();return}
  if req.Op=="toggle"{
   if !providerID.MatchString(strings.TrimPrefix(req.Provider,"py:")){fail();return}
   q:="DELETE FROM disabled WHERE name=?";if req.Replace{q="INSERT OR IGNORE INTO disabled VALUES(?)"}
   if _,e:=s.db.Exec(q,req.Provider);e!=nil{fail();return}
  }
  json.NewEncoder(w).Encode(plugins(s.db));return
 }
 if req.Provider!=""&&(req.Op=="metadata"||req.Op=="cacheCover")&&(!ok||!enabled(s.db,req.Provider)){fail();return}
 if req.Op=="cover"||req.Op=="cacheCover"{
  if !ok{fail();return}
  data,e:=l.cover(t,req);if e!=nil{w.WriteHeader(404);return}
  w.Header().Set("Content-Type","image/jpeg");w.Write(data);return
 }
 if req.Op=="matches"{if !ok{fail();return};out:=Result{Selected:[]Selection{}};if collect(s.db,true,req,&out)!=nil{fail();return};if l.selections==nil{l.selections=map[string][]Selection{}};l.selections[t]=out.Selected;json.NewEncoder(w).Encode(out.Selected);return}
 if req.Op=="batch"{if req.All{req.Selected=l.selections[t]};if !ok||batch(s.db,req)!=nil{w.WriteHeader(409);return};w.WriteHeader(204);return}
 if req.Op=="play"||req.Op=="locate"{if !ok||launch(s.db,req.VideoID,req.Op)!=nil{fail();return};w.WriteHeader(204);return}
 if req.Op=="aliases"||req.Op=="merge"{
  if !ok||l.cancel!=nil{fail();return}
  var e error
  if req.Op=="merge"{e=merge(s.db,req)}else{e=setAliases(s.db,req)}
  if e!=nil{w.WriteHeader(409);return}
  w.WriteHeader(204);return
 }
 if req.Op=="detail"{
  if scoped==nil||req.Focus<1{fail();return}
  out:=Result{}
  if e:=collect(scoped,!req.Public,Request{Focus:req.Focus},&out);e!=nil||len(out.Items)!=1{fail();return}
  var aliases []string
  ar,e:=scoped.Query("SELECT name FROM aliases WHERE item=? ORDER BY name",req.Focus);if e!=nil{fail();return}
  for ar.Next(){var name string;if ar.Scan(&name)==nil{aliases=append(aliases,name)}};ar.Close()
  var titles []Link
  rs,e:=scoped.Query("SELECT l.id,coalesce(nullif(d.inverse,''),l.role),i.id,i.title,(SELECT json_group_array(json_object('Name',name,'Kind',kind,'Value',value)) FROM edge_values WHERE edge=l.id) FROM links l JOIN items i ON i.id=l.item LEFT JOIN role_defs d ON d.name=l.role WHERE l.target=? AND l.item NOT IN (SELECT item FROM trash) ORDER BY i.id DESC,l.id",req.Focus)
  if e!=nil{fail();return}
  defer rs.Close()
  for rs.Next(){var x Link;var raw string;if rs.Scan(&x.ID,&x.Role,&x.Target,&x.Title,&raw)!=nil||json.Unmarshal([]byte(raw),&x.Fields)!=nil{fail();return};titles=append(titles,x)}
  json.NewEncoder(w).Encode(map[string]any{"Entry":out.Items[0],"Incoming":titles,"Aliases":aliases});return
 }
 if req.Op=="metadata"{if !ok{fail();return};if req.Provider=="fanza"{if _,err:=provider("fanza");err!=nil{w.WriteHeader(424);return}};reply,e:=l.metadata(t,req);if e!=nil{w.WriteHeader(422);return};json.NewEncoder(w).Encode(reply);return}
 if req.Op=="analyze"{if !ok{fail();return};reply,e:=l.analyze(t,req);if e!=nil{fail();return};json.NewEncoder(w).Encode(reply);return}
 if req.Op=="scan"{if !ok{fail();return};summary,e:=l.scan(t,req.Root);if e!=nil{w.WriteHeader(409);return};json.NewEncoder(w).Encode(summary);return}
 if req.Op=="add"||req.Op=="edit"{
  i:=req.Item
  db:=l.public
  if i.Private{if !ok{fail();return};db=s.db}
  if (req.Op=="edit")!=(i.ID>0)||i.ID<0{fail();return}
  if err:=saveBundle(db,i,req.Image,req.Files);err!=nil{w.WriteHeader(409);return}
  w.WriteHeader(204);return
 }
 if req.Op!="list"||req.Offset<0{fail();return}
 out:=Result{Items:[]Item{},Tags:[]string{},Rules:map[string]string{}}
 rulesDB:=l.public;if ok{rulesDB=s.db}
 ruleRows,err:=rulesDB.Query("SELECT name,rule FROM smart");if err!=nil{fail();return}
 for ruleRows.Next(){var k,v string;if ruleRows.Scan(&k,&v)==nil{out.Rules[k]=v}};ruleRows.Close()
 if ok{if collect(s.db,true,req,&out)!=nil{fail();return}}
 if l.book==nil&&!req.PrivateOnly&&req.Actor==0&&!req.Wall{if collect(l.public,false,req,&out)!=nil{fail();return}}
 json.NewEncoder(w).Encode(out)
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
 if e=os.MkdirAll(dir,0700);e!=nil{panic(fmt.Errorf("无法创建数据目录 %q，请将程序放到可写位置或指定 KOLLECTION_DATA_DIR: %w",dir,e))}
 shelf,e:=openShelf(dir);if e!=nil{panic(fmt.Errorf("无法打开收藏库目录 %q，请检查是否重复启动、目录权限和可用空间: %w",dir,e))}
 defer shelf.close()
 ln,e:=net.Listen("tcp4","127.0.0.1:5279");if e!=nil{ln,e=net.Listen("tcp4","127.0.0.1:0")};if e!=nil{panic("cannot listen")}
 host:=ln.Addr().String()
 fmt.Println("Kollection "+version+"   http://"+host)
 go func(){for range time.Tick(time.Second){shelf.tick()}}()
 server:=http.Server{ReadTimeout:10*time.Second,WriteTimeout:10*time.Minute,Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("Content-Security-Policy","default-src 'self'; img-src 'self' blob:; media-src 'self' blob:; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
  if r.TLS==nil&&r.Host!=host{w.WriteHeader(403);return}
  switch r.URL.Path{
  case "/":w.Header().Set("Content-Type","text/html; charset=utf-8");fmt.Fprint(w,strings.ReplaceAll(page,"__VERSION__",version))
  case "/capture":shelf.capture(w,r)
  case "/libraries":shelf.manage(w,r)
  case "/browser.zip":if r.TLS!=nil||r.Method!="GET"{http.NotFound(w,r);return};browserZip(w)
  case "/plugin-kit.zip":if r.TLS!=nil||r.Method!="GET"{http.NotFound(w,r);return};sendKit(w)
  case "/vue.js":w.Header().Set("Content-Type","text/javascript");fmt.Fprint(w,vue)
  case "/api":w.Header().Set("Content-Type","application/json");shelf.route(w,r)
  default:w.WriteHeader(404)
  }
 })}
 serveLAN(server.Handler)
 if len(os.Args)<2||os.Args[1]!="--headless"{go desktop(&server,"http://"+host,len(os.Args)<2||os.Args[1]!="--tray")}
 if e:=server.Serve(ln);e!=nil&&e!=http.ErrServerClosed{panic("server stopped")}
}
