package main
import("database/sql";"time")
type Work struct{Kind,Root,State string;Cursor int64;Done,Failed int}
func checkpoint(db *sql.DB,j Work)error{
 _,e:=db.Exec("INSERT OR REPLACE INTO jobs VALUES(1,?,?,?,?,?,?)",j.Kind,j.Root,j.State,j.Cursor,j.Done,j.Failed);return e
}
func(l *Library) job(t string,r Request)(Work,error){
 db:=l.sessions[t].db
 var j Work
 e:=db.QueryRow("SELECT kind,root,state,cursor,done,failed FROM jobs WHERE id=1").Scan(&j.Kind,&j.Root,&j.State,&j.Cursor,&j.Done,&j.Failed)
 if e!=nil&&e!=sql.ErrNoRows{return j,e}
 if l.worker==""&&j.State=="运行中"{j.State="已暂停"}
 if r.Op=="jobStatus"{return j,nil}
 if r.Op=="jobPause"{
  if l.worker!=t{return j,invalid}
  l.worker="";if l.cancel!=nil&&l.owner==t{l.cancel()};j.State="已暂停";return j,checkpoint(db,j)
 }
 if l.worker!=""||l.cancel!=nil{return j,invalid}
 if r.Op=="jobStart"{
  if r.Kind!="参数分析"&&r.Kind!="重复检测"{return j,invalid}
  var n int
  if db.QueryRow("SELECT count(*) FROM roots WHERE path=?",r.Root).Scan(&n)!=nil||n!=1{return j,invalid}
  j=Work{Kind:r.Kind,Root:r.Root}
 }else if j.Root==""||j.State=="已完成"{return j,invalid}
 j.State="运行中"
 if e=checkpoint(db,j);e!=nil{return j,e}
 l.worker=t
 go l.runWork(t,j)
 return j,nil
}
func(l *Library) runWork(t string,j Work){
 for{
  l.Lock()
  s,ok:=l.sessions[t]
  if !ok||l.worker!=t{l.Unlock();return}
  if time.Now().After(s.until){l.lock(t);l.Unlock();return}
  var result ProbeReply;var e error
  if j.Kind=="参数分析"{result,e=l.analyze(t,Request{Root:j.Root,Cursor:j.Cursor})}else{result,e=l.hashNext(t,j)}
  if l.worker!=t{l.Unlock();return}
  switch{
  case e!=nil||result.Status=="tool"||result.Status=="busy":j.State="已暂停"
  case result.Status=="done":j.State="已完成"
  default:j.Cursor=result.Cursor;j.Done++;if result.Status=="failed"{j.Failed++}
  }
  if checkpoint(s.db,j)!=nil||j.State!="运行中"{l.worker="";l.Unlock();return}
  l.Unlock();time.Sleep(40*time.Millisecond)
 }
}
