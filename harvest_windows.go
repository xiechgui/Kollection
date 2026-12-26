package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "fmt"
 "net"
 "net/http"
 "net/netip"
 "net/url"
 "path"
 "slices"
 "strings"
 "time"
)

const harvestDDL=`
CREATE TABLE IF NOT EXISTS harvest(
 id INTEGER PRIMARY KEY AUTOINCREMENT, body TEXT NOT NULL, state TEXT NOT NULL,
 due INTEGER NOT NULL, info TEXT NOT NULL DEFAULT '', batch INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS harvest_next ON harvest(state,due,id);
CREATE TABLE IF NOT EXISTS listeners(plugin TEXT PRIMARY KEY,digest TEXT,tag TEXT);`

type Harvest struct{
 Plugin,Digest,Title,URL,Media,Role string
 Root,Rev,Batch int64
 Run,Daily,Update,Download bool
 Suggest Proposal
 External []WebID
}
type HarvestLine struct{
 ID,Due,Batch int64
 Title,Plugin,State,Info string
 Daily bool
}
type flight struct{db *sql.DB;id int64;token,plugin string;cancel context.CancelFunc}

func safePublic(a netip.Addr)bool{
 a=a.Unmap()
 if !a.IsGlobalUnicast()||a.IsPrivate()||a.IsLoopback()||a.IsLinkLocalUnicast(){return false}
 for _,block:=range []string{"0.0.0.0/8","100.64.0.0/10","192.0.0.0/24","198.18.0.0/15","240.0.0.0/4","2001::/32","2002::/16","64:ff9b::/96"}{
  if netip.MustParsePrefix(block).Contains(a){return false}
 }
 return a.Is4()||netip.MustParsePrefix("2000::/3").Contains(a)
}
func publicDial(ctx context.Context,network,addr string)(net.Conn,error){
 h,p,e:=net.SplitHostPort(addr);if e!=nil||p!="443"{return nil,invalid}
 ips,e:=net.DefaultResolver.LookupNetIP(ctx,"ip",h);if e!=nil{return nil,invalid}
 d:=net.Dialer{Timeout:8*time.Second}
 for _,a:=range ips{
  if !safePublic(a){continue}
  c,err:=d.DialContext(ctx,"tcp",net.JoinHostPort(a.String(),p));if err==nil{return c,nil}
 }
 return nil,invalid
}
func directURL(raw string)(*url.URL,error){
 u,e:=url.Parse(raw)
 if e!=nil||len(raw)>8192||u.Scheme!="https"||u.User!=nil||u.Hostname()==""||u.Port()!=""&&u.Port()!="443"{return nil,invalid}
 return u,nil
}
func publicGet(ctx context.Context,raw string,limit int64)([]byte,error){
 if _,e:=directURL(raw);e!=nil{return nil,e}
 c:=http.Client{Transport:&http.Transport{DialContext:publicDial,DisableKeepAlives:true,TLSHandshakeTimeout:10*time.Second},
  CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 req,e:=http.NewRequestWithContext(ctx,"GET",raw,nil);if e!=nil{return nil,e}
 res,e:=c.Do(req);if e!=nil{return nil,e};defer res.Body.Close()
 if res.StatusCode!=200||res.ContentLength>limit{return nil,invalid}
 return limited(res.Body,limit)
}
func mediaName(raw string)(string,error){
 u,e:=directURL(raw);if e!=nil{return "",e}
 name:=path.Base(u.Path)
 if mediaTypes[strings.ToLower(path.Ext(name))]==""||len(name)>512||strings.ContainsAny(name,"\\:\r\n"){return "",invalid}
 return name,nil
}
func harvestItem(db *sql.DB,id int64)(Item,error){
 var out Result
 if id<=0||collect(db,false,Request{Focus:id},&out)!=nil||len(out.Items)!=1{return Item{},invalid}
 return out.Items[0],nil
}
func seenWork(db *sql.DB,h Harvest)(bool,error){
 if h.URL!=""{
  hit,e:=findWeb(db,h.URL)
  if e!=nil||hit.ID!=0{return hit.ID!=0,e}
 }else if len(h.External)==0||len(h.Suggest.Tags)==0{return false,invalid}
 for _,id:=range h.External{
  if !id.valid(){return false,invalid}
  hit,e:=lookupID(db,id)
  if e!=nil||hit.ID!=0{return hit.ID!=0,e}
 }
 return false,nil
}
// The worker owns the library lock again before it reads a target or commits.
// A completed download never creates a second copy on replay after a crash.
func storeWork(db *sql.DB,h Harvest,files []Asset,root int64)(string,error){
 var i Item
 if h.Update{
  var e error
  i,e=harvestItem(db,root)
  if e!=nil||i.Rev!=h.Rev||i.Storage!=""||files!=nil{return "",invalid}
 }else{
  seen,e:=seenWork(db,h);if e!=nil{return "",e}
  if seen{return "已跳过重复项",nil}
  i=Item{Title:h.Title,External:h.External}
  if h.URL!=""{
   i.Fields=[]Field{{"来源链接","文本",h.URL}}
   if len(h.Suggest.Tags)==0{i.Tags="网页"}
  }
  if h.Role!=""{
   if root==0||strings.TrimSpace(h.Role)!=h.Role||len(h.Role)>96||h.Role=="所属收藏"{return "",invalid}
   i.Links=[]Link{{Role:h.Role,Target:root}}
  }
 }
 out,e:=previewExtension(db,"item.enrich",i,&h.Suggest);if e!=nil{return "",e}
 if h.Update{i.External=h.External}
 if h.Update&&len(h.External)==0&&len(out.Tags)+len(out.Fields)+len(out.Links)==0{return "无需修改",nil}
 i.Tags=strings.TrimSpace(i.Tags+" "+strings.Join(out.Tags," "))
 i.Fields=append(i.Fields,out.Fields...);i.Links=append(i.Links,out.Links...)
 return "已保存",commitBundle(db,i,nil,files,h.Plugin=="")
}
type harvestWriter interface{Exec(string,...any)(sql.Result,error)}
func enqueue(db harvestWriter,h Harvest)(int64,error){
 if h.Media!=""{if _,e:=mediaName(h.Media);e!=nil{return 0,e}}
 if !h.Run&&!h.Update{
  if h.URL==""{if len(h.External)==0||len(h.Suggest.Tags)==0{return 0,invalid}}else if _,e:=webID(h.URL);e!=nil{return 0,e}
 }
 if strings.TrimSpace(h.Title)==""||len(h.Title)>1024{return 0,invalid}
 b,e:=json.Marshal(h);if e!=nil||len(b)>256<<10{return 0,invalid}
 result,e:=db.Exec("INSERT INTO harvest(body,state,due,batch) VALUES(?,'待执行',?,?)",string(b),time.Now().Unix(),h.Batch)
 if e!=nil{return 0,e};return result.LastInsertId()
}
func harvestList(db *sql.DB)([]HarvestLine,error){
 rows,e:=db.Query("SELECT id,body,state,due,info,batch FROM harvest ORDER BY state='已完成',id DESC LIMIT 500")
 if e!=nil{return nil,e};defer rows.Close()
 result:=[]HarvestLine{}
 for rows.Next(){
  var h Harvest;var row HarvestLine;var raw string
  if rows.Scan(&row.ID,&raw,&row.State,&row.Due,&row.Info,&row.Batch)!=nil||json.Unmarshal([]byte(raw),&h)!=nil{return nil,invalid}
  row.Plugin=h.Plugin;row.Title=h.Title;row.Daily=h.Daily;result=append(result,row)
 }
 return result,rows.Err()
}
func(l *Library) stopHarvest(db *sql.DB,id int64,plugin string){
 if j:=l.running;j!=nil&&(l.book!=nil||(j.db==l.public)==(db==l.public))&&(id==0||j.id==id)&&(plugin==""||j.plugin==plugin){
  j.cancel();l.running=nil
  j.db.Exec("UPDATE harvest SET state='已暂停' WHERE id=?",j.id)
 }
}
func(l *Library) pollHarvest(){
 l.Lock();defer l.Unlock()
 if l.running!=nil{return}
 if l.privateFirst&&l.startPrivate(){l.privateFirst=false;return}
 if l.public!=nil&&l.startHarvest(l.public,""){l.privateFirst=true;return}
 l.startPrivate()
}
func(l *Library) startPrivate()bool{
 for token,s:=range l.sessions{if !s.lan&&time.Now().Before(s.until){return l.startHarvest(s.db,token)}}
 return false
}
func(l *Library) startHarvest(db *sql.DB,token string)bool{
 var id int64;var raw string;var h Harvest
 if db.QueryRow("SELECT id,body FROM harvest WHERE state='待执行' AND due<=? ORDER BY due,id LIMIT 1",time.Now().Unix()).Scan(&id,&raw)!=nil{return false}
 if json.Unmarshal([]byte(raw),&h)!=nil{db.Exec("UPDATE harvest SET state='失败' WHERE id=?",id);return false}
 timeout:=2*time.Minute
 var x extension
 if h.Run&&h.Daily{
  if i,e:=harvestItem(db,h.Root);e==nil{h.Rev=i.Rev}
 }
 if h.Plugin!=""{
  x=loadExtension(h.Plugin)
  if !granted(db,x)||x.Digest!=h.Digest{db.Exec("UPDATE harvest SET state='已暂停',info='请检查授权或插件版本' WHERE id=?",id);return false}
  if h.Run{timeout=time.Duration(x.TimeoutMS)*time.Millisecond;if timeout==0{timeout=15*time.Second}}
 }
 ctx,cancel:=context.WithTimeout(context.Background(),timeout)
 j:=&flight{db,id,token,h.Plugin,cancel};l.running=j
 // Keep the persisted state pending so a process restart can replay it.
 go l.perform(ctx,j,h,x)
 return true
}
func(l *Library) perform(ctx context.Context,j *flight,h Harvest,x extension){
 defer j.cancel()
 db:=j.db
 var files []Asset;var e error;var plan []Harvest;var info string
 if h.Run{
  plan,e=l.discover(ctx,j,h,x)
 }else if h.Media!=""{
  l.Lock()
  if l.running!=j{l.Unlock();return}
  seen,err:=seenWork(db,h);l.Unlock()
  if err!=nil{e=err}else if !seen{
   var data []byte;var name string
   name,e=mediaName(h.Media)
   if e==nil{data,e=publicGet(ctx,h.Media,32<<20)}
   if e==nil{files=[]Asset{{Name:name,Data:data}}}
  }else{info="已跳过重复项"}
 }
 l.Lock();defer l.Unlock()
 if l.running!=j{return}
 l.running=nil
 if j.token!=""{s,ok:=l.sessions[j.token];if !ok||s.db!=db||!time.Now().Before(s.until){return}}
 if ctx.Err()!=nil{e=invalid}
 if h.Plugin!=""&&(!granted(db,x)||loadExtension(h.Plugin).Digest!=h.Digest){e=invalid}
 state:="已完成";due:=time.Now().Unix()
 if e==nil&&h.Run{
  var tx *sql.Tx
  tx,e=db.Begin()
  if e==nil{
   defer tx.Rollback()
   if !exists(tx,"SELECT 1 FROM items WHERE id=? AND rev=? AND id NOT IN (SELECT item FROM trash)",h.Root,h.Rev){e=invalid}
   for _,child:=range plan{if e!=nil{break};_,e=enqueue(tx,child)}
   info=fmt.Sprintf("已提交 %d 项",len(plan))
   if h.Daily{state="待执行";due+=86400}
   if e==nil{_,e=tx.Exec("UPDATE harvest SET state=?,info=?,due=? WHERE id=?",state,info,due,j.id)}
   if e==nil{e=tx.Commit()};if e==nil{return}
  }
 }else if e==nil&&info==""{info,e=storeWork(db,h,files,h.Root)}
 if e!=nil{state="失败";info="请检查链接、权限、插件输出和条目版本";if ctx.Err()!=nil{info="执行超时"}}
 db.Exec("UPDATE harvest SET state=?,info=?,due=? WHERE id=?",state,info,due,j.id)
}

func (l *Library) flows(db *sql.DB,r Request)(map[string]any,error){
 switch r.Kind{
 case "run","listen":
  x:=loadExtension(r.Provider)
  if x.API!=2||!granted(db,x)||x.Digest!=r.Key{return nil,invalid}
  if r.Kind=="listen"{
   if x.MatchTag==""||!slices.Contains(x.Permissions,"events.subscribe"){return nil,invalid}
   if _,e:=db.Exec("INSERT OR REPLACE INTO listeners VALUES(?,?,?)",x.ID,x.Digest,x.MatchTag);e!=nil{return nil,e}
  }else{
   i,e:=harvestItem(db,r.Focus)
   if e!=nil||i.Storage!=""||i.Rev!=r.Item.Rev||!matchesPlugin(i,x.MatchTag){return nil,invalid}
   _,e=enqueue(db,Harvest{Plugin:x.ID,Digest:x.Digest,Title:i.Title,Root:i.ID,Rev:i.Rev,Run:true,Daily:r.All,Download:r.Replace})
   if e!=nil{return nil,e}
  }
 case "unlisten":
  if _,e:=db.Exec("DELETE FROM listeners WHERE plugin=?",r.Provider);e!=nil{return nil,e}
 case "pause","resume","cancel":
  if r.Focus<1{return nil,invalid}
  state:=map[string]string{"pause":"已暂停","resume":"待执行","cancel":"已取消"}[r.Kind]
  id:=r.Focus
  if j:=l.running;j!=nil&&(l.book!=nil||(j.db==l.public)==(db==l.public)){
   var batch int64
   if db.QueryRow("SELECT batch FROM harvest WHERE id=?",j.id).Scan(&batch)==nil&&(j.id==id||batch==id){l.stopHarvest(db,j.id,"")}
  }
  if _,e:=db.Exec("UPDATE harvest SET state=?,due=?,info='' WHERE (id=? OR batch=?) AND state NOT IN ('已完成','已取消')",state,time.Now().Unix(),id,id);e!=nil{return nil,e}
 case "clear":
  if _,e:=db.Exec("DELETE FROM harvest WHERE state IN ('已完成','已取消')");e!=nil{return nil,e}
 case "":
 default:return nil,invalid
 }
 data,e:=harvestList(db);if e!=nil{return nil,e}
 if j:=l.running;j!=nil&&(l.book!=nil||(j.db==l.public)==(db==l.public)){
  for n:=range data{if data[n].ID==j.id{data[n].State="执行中"}}
 }
 rows,e:=db.Query("SELECT plugin FROM listeners");if e!=nil{return nil,e};defer rows.Close()
 listeners:=[]string{}
 for rows.Next(){var name string;if e=rows.Scan(&name);e!=nil{return nil,e};listeners=append(listeners,name)}
 return map[string]any{"Tasks":data,"Listeners":listeners},rows.Err()
}
func matchesPlugin(i Item,tag string)bool{
 if tag==""{return true}
 paths,_:=tags(i.Tags)
 for _,p:=range paths{if under(p,tag){return true}}
 return false
}
// Only the direct save/import path dispatches events. Plugin commits never fan out.
func createdEvents(tx *sql.Tx,i Item)error{
 rows,e:=tx.Query("SELECT plugin,digest,tag FROM listeners");if e!=nil{return e};defer rows.Close()
 for rows.Next(){
  var id,digest,tag string
  if e=rows.Scan(&id,&digest,&tag);e!=nil{return e}
  if matchesPlugin(i,tag)&&len(i.Title)<=1024{
   if _,e=enqueue(tx,Harvest{Root:i.ID,Rev:1,Title:i.Title,Plugin:id,Digest:digest,Run:true});e!=nil{return e}
  }
 }
 return rows.Err()
}
