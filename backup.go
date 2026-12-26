package main

import(
 "database/sql"
 "os"
 "path/filepath"
 "sort"
 "regexp"
 "strings"
 "time"
)

// Use a fresh SQLCipher connection for private snapshots. Do not export plaintext.
var tables=[]string{"tag_defs","prop_defs","role_defs","bindings","tag_roles","items","membership","fields","links","edge_values","aliases","roots","videos","groups_media","technical","artwork","volumes","variants","fingerprints","disabled","frames","smart","trash","pictures","templates","presentation","assets","file_nodes","tag_views","web_ids","template_choices","editor_drafts"}
func copyLibrary(src,dst *sql.DB)error{return transferLibrary(src,dst,false)}
func transferLibrary(src,dst *sql.DB,converting bool)error{
 tables:=tables
 if converting{tables=append(append([]string{},tables...),"jobs","extension_grants","listeners","harvest")}
 from,e:=src.Begin();if e!=nil{return e};defer from.Rollback()
 var check string
 if e=from.QueryRow("PRAGMA integrity_check").Scan(&check);e!=nil||check!="ok"{return invalid}
 var version int
 if e=from.QueryRow("PRAGMA user_version").Scan(&version);e!=nil||version!=3{return invalid}
 tx,e:=dst.Begin();if e!=nil{return e};defer tx.Rollback()
 if _,e=tx.Exec("PRAGMA defer_foreign_keys=ON; DELETE FROM listeners; DELETE FROM harvest; DELETE FROM web_ids; DELETE FROM extension_grants; DELETE FROM jobs; DELETE FROM idx");e!=nil{return e}
 for n:=len(tables)-1;n>=0;n--{if _,e=tx.Exec("DELETE FROM "+tables[n]);e!=nil{return e}}
 for _,name:=range tables{
  if name=="editor_drafts"||name=="template_choices"||name=="web_ids"||name=="tag_views"||name=="volumes"||name=="variants"||name=="fingerprints"||name=="disabled"||name=="frames"||name=="smart"||name=="trash"||name=="pictures"||name=="templates"||name=="presentation"||name=="assets"{var n int;if e=from.QueryRow("SELECT count(*) FROM sqlite_master WHERE name=?",name).Scan(&n);e!=nil{return e};if n==0{continue}}
  cols:="rowid,*";if name=="items"{cols="*"}
  rows,err:=from.Query("SELECT "+cols+" FROM "+name+" ORDER BY rowid");if err!=nil{return err}
  columns,err:=rows.Columns();if err!=nil{rows.Close();return err}
  dest:="";if name!="items"{
   names:=[]string{"rowid"}
   for _,c:=range columns[1:]{if !columnName.MatchString(c){rows.Close();return invalid};names=append(names,c)}
   dest="("+strings.Join(names,",")+")"
  }
  stmt,err:=tx.Prepare("INSERT INTO "+name+dest+" VALUES(?"+strings.Repeat(",?",len(columns)-1)+")")
  if err!=nil{rows.Close();return err}
  vals:=make([]any,len(columns));ptr:=make([]any,len(columns));for n:=range vals{ptr[n]=&vals[n]}
  for rows.Next(){
   if err=rows.Scan(ptr...);err!=nil{break}
   if _,err=stmt.Exec(vals...);err!=nil{break}
  }
  rows.Close();stmt.Close();if err!=nil{return err};if err=rows.Err();err!=nil{return err}
 }
 if converting{
  if _,e=tx.Exec("DELETE FROM sqlite_sequence");e!=nil{return e}
  seq,err:=from.Query("SELECT name,seq FROM sqlite_sequence");if err!=nil{return err}
  for seq.Next(){
   var name string;var val int64
   if err=seq.Scan(&name,&val);err==nil{_,err=tx.Exec("INSERT INTO sqlite_sequence(name,seq) VALUES(?,?)",name,val)}
   if err!=nil{seq.Close();return err}
  }
  seq.Close();if err=seq.Err();err!=nil{return err}
 }
 if e=seedWeb(tx);e!=nil{return e}
 if e=tx.QueryRow("PRAGMA integrity_check").Scan(&check);e!=nil||check!="ok"{return invalid}
 return tx.Commit()
}
var columnName=regexp.MustCompile("^[A-Za-z_]+$")
var snapshotName=regexp.MustCompile("^(public|store)-[0-9]{8}-[0-9]{6}-[0-9]{9}[.]db$")

func snapshot(db *sql.DB,dir,prefix,key string)(string,error){
 if (prefix=="store")!=(key!=""){return "",invalid}
 if e:=os.MkdirAll(dir,0700);e!=nil{return "",e}
 tmp,e:=os.CreateTemp(dir,".new-*");if e!=nil{return "",e}
 name:=tmp.Name();tmp.Close();defer os.Remove(name)
 target,e:=open(name,key);if e!=nil{return "",e}
 if e=schema(target);e==nil{e=copyLibrary(db,target)}
 ce:=target.Close();if e!=nil{return "",e};if ce!=nil{return "",ce}
 id:=prefix+"-"+strings.ReplaceAll(time.Now().Format("20060102-150405.000000000"),".","-")+".db"
 return id,os.Rename(name,filepath.Join(dir,id))
}
func(l *Library) backups(t string,r Request)([]string,error){
 dir:=filepath.Join(l.folder,"backups")
 prefix,key,db:="public","",l.public
 if t!=""{prefix,key,db="store",r.Password,l.sessions[t].db}
 pathDB:=filepath.Join(l.folder,"store.db")
 if l.book!=nil{
  pathDB=l.book.file
  dir=l.book.backups
  if !l.book.Encrypted{prefix="public";key=""}
 }
 // Resolve both historical snapshot prefixes within this library only.
 location:=func(name string)string{
  if l.book==nil||strings.HasPrefix(name,prefix+"-"){return dir}
  previous:=*l.book;previous.Encrypted=!previous.Encrypted;previous.paths()
  return previous.backups
 }
 if r.Op!="backups"{
  if l.cancel!=nil{return nil,invalid}
  if prefix=="store"{
   if len([]rune(key))<12{return nil,invalid}
   test,e:=open(pathDB,key);if e!=nil{return nil,e};test.Close()
  }
  if r.Op=="restore"{
   if !snapshotName.MatchString(r.Snapshot)||l.book==nil&&!strings.HasPrefix(r.Snapshot,prefix+"-"){return nil,invalid}
   path:=filepath.Join(location(r.Snapshot),r.Snapshot)
   if st,e:=os.Lstat(path);e!=nil||!st.Mode().IsRegular(){return nil,invalid}
   oldKey:=key
   if strings.HasPrefix(r.Snapshot,"public-"){oldKey=""}else if r.SnapshotPassword!=""{oldKey=r.SnapshotPassword}
   if oldKey==""&&strings.HasPrefix(r.Snapshot,"store-"){return nil,invalid}
   src,e:=open(path,oldKey);if e!=nil{return nil,e};defer src.Close()
   if _,e=snapshot(db,dir,prefix,key);e!=nil{return nil,e}
   l.stopHarvest(db,0,"");if db==l.public||l.book!=nil{l.bridge=pairing{}}
   if e=copyLibrary(src,db);e!=nil{return nil,e}
   if t!=""{for token:=range l.sessions{l.lock(token)}}
   return []string{},nil
  }
  if _,e:=snapshot(db,dir,prefix,key);e!=nil{return nil,e}
 }
 out:=[]string{}
 for _,p:=range []string{"public","store"}{
  if l.book==nil&&p!=prefix{continue}
  list,e:=os.ReadDir(location(p+"-"));if e!=nil&&!os.IsNotExist(e){return nil,e}
  for _,x:=range list{if x.Type().IsRegular()&&snapshotName.MatchString(x.Name())&&strings.HasPrefix(x.Name(),p+"-"){out=append(out,x.Name())}}
 }
 sort.Sort(sort.Reverse(sort.StringSlice(out)))
 return out,nil
}
