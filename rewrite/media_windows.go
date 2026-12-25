package main

import (
 "context"
 "database/sql"
 "io/fs"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "syscall"
 "time"
)

const mediaDDL=`CREATE TABLE IF NOT EXISTS trash(item INTEGER PRIMARY KEY,removed TEXT);
CREATE TABLE IF NOT EXISTS smart(name TEXT PRIMARY KEY,rule TEXT);
CREATE TABLE IF NOT EXISTS frames(video INTEGER PRIMARY KEY,stamp INTEGER,bytes INTEGER,second INTEGER,pic BLOB);
CREATE TABLE IF NOT EXISTS disabled(name TEXT PRIMARY KEY COLLATE NOCASE);
CREATE TABLE IF NOT EXISTS personal(item INTEGER PRIMARY KEY,rating INTEGER,favorite INTEGER,state TEXT);
CREATE TABLE IF NOT EXISTS watched(item INTEGER,stamp TEXT);
CREATE INDEX IF NOT EXISTS watched_item ON watched(item);
CREATE TABLE IF NOT EXISTS fingerprints(video INTEGER PRIMARY KEY,bytes INTEGER,stamp INTEGER,hash TEXT);
CREATE TABLE IF NOT EXISTS variants(video INTEGER PRIMARY KEY,label TEXT);
CREATE TABLE IF NOT EXISTS volumes(root TEXT PRIMARY KEY,guid TEXT);
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY,kind TEXT,root TEXT,state TEXT,cursor INTEGER,done INTEGER,failed INTEGER);
CREATE TABLE IF NOT EXISTS aliases(name TEXT PRIMARY KEY,item INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS alias_item ON aliases(item);
CREATE INDEX IF NOT EXISTS links_actor ON links(role,target,item);
CREATE INDEX IF NOT EXISTS title_order ON items(title COLLATE NOCASE);
CREATE TABLE IF NOT EXISTS assets(id INTEGER PRIMARY KEY AUTOINCREMENT,item INTEGER NOT NULL,pos INTEGER NOT NULL,name TEXT NOT NULL,path TEXT NOT NULL,mime TEXT NOT NULL,data BLOB,thumb BLOB);
CREATE INDEX IF NOT EXISTS asset_order ON assets(item,pos,id);
CREATE TABLE IF NOT EXISTS templates(id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT UNIQUE COLLATE NOCASE,rev INTEGER,body TEXT);
CREATE TABLE IF NOT EXISTS presentation(item INTEGER PRIMARY KEY,body TEXT);
CREATE TABLE IF NOT EXISTS pictures(item INTEGER PRIMARY KEY,mime TEXT NOT NULL,original BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS artwork(item INTEGER PRIMARY KEY,data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS roots(path TEXT PRIMARY KEY, offline INTEGER DEFAULT 0);
 CREATE TABLE IF NOT EXISTS videos(path TEXT PRIMARY KEY,root TEXT,item INTEGER,bytes INTEGER,mtime INTEGER,missing INTEGER DEFAULT 0);
 CREATE INDEX IF NOT EXISTS video_bytes ON videos(bytes);
 CREATE INDEX IF NOT EXISTS video_item ON videos(item);
 CREATE INDEX IF NOT EXISTS video_root ON videos(root);
 CREATE TABLE IF NOT EXISTS technical(path TEXT PRIMARY KEY,bytes INTEGER,stamp INTEGER,info TEXT);
 CREATE TABLE IF NOT EXISTS groups_media(code TEXT PRIMARY KEY,item INTEGER);`

type Video struct{ Second int; Label string; ID int64; Info *StreamInfo; Path string; Bytes,Modified int64; Missing,Offline bool }
type candidate struct{ Video; Code,Title,Quality string; Star bool }
type Summary struct{ Found,Added,Changed,Unchanged,Missing,Created int; Offline bool }
var idPattern=regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([0-9]{0,2}[a-z]{2,12})[-_ ]([0-9]{3,6})(?:[^0-9]|$)`)
var resolution=regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([468]K|1080P|2160P)(?:[^a-z0-9]|$)`)
var videoExt=map[string]bool{".mp4":true,".mkv":true,".mov":true,".m4v":true,".avi":true,".wmv":true,".ts":true,".m2ts":true,".webm":true,".mpg":true,".flv":true}

func parseVideo(path,root string,info fs.FileInfo)candidate{
 name:=strings.TrimSuffix(filepath.Base(path),filepath.Ext(path))
 c:=candidate{Video:Video{Path:path,Bytes:info.Size(),Modified:info.ModTime().UnixNano()},Title:name}
 extract:=func(s string)string{
  m:=idPattern.FindStringSubmatch(s)
  if len(m)==0{return ""}
  return strings.ToUpper(m[1])+"-"+m[2]
 }
 c.Code=extract(name)
 for d:=filepath.Dir(path);;d=filepath.Dir(d){
  base:=filepath.Base(d)
  if code:=extract(base);code!=""&&(c.Code==""||c.Code==code){c.Title=base;c.Code=code;break}
  if d==root||filepath.Dir(d)==d{break}
 }
 c.Star=strings.HasPrefix(c.Title,"★")||strings.HasPrefix(name,"★")
 if m:=resolution.FindStringSubmatch(c.Title+" "+name);len(m)>0{c.Quality=strings.ToUpper(m[1])}
 return c
}
func cleanRoot(raw string)(string,error){
 p:=filepath.Clean(strings.Trim(strings.TrimSpace(raw),`"`))
 if !filepath.IsAbs(p)||len(filepath.VolumeName(p))!=2||len(p)<=3||strings.Contains(p[2:],":"){return "",invalid}
 drive,_:=syscall.UTF16PtrFromString(p[:3])
 if drive==nil{return "",invalid}
 return strings.ToUpper(p[:1])+p[1:],nil
}
func reparse(path string)(bool,error){
 p,e:=syscall.UTF16PtrFromString(path);if e!=nil{return false,e}
 attr,e:=syscall.GetFileAttributes(p)
 return attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT!=0,e
}
func walk(ctx context.Context,root string)([]candidate,error){
 for d:=root;len(d)>3;d=filepath.Dir(d){
  skip,e:=reparse(d);if e!=nil{return nil,e};if skip{return nil,invalid}
 }
 st,e:=os.Stat(root);if e!=nil{return nil,e};if !st.IsDir(){return nil,invalid}
 var out []candidate
 e=filepath.WalkDir(root,func(p string,d fs.DirEntry,err error)error{
  if err!=nil{return err}
  if ctx.Err()!=nil{return ctx.Err()}
  if d.Type()&os.ModeSymlink!=0{return nil}
  if !d.IsDir()&&!videoExt[strings.ToLower(filepath.Ext(p))]{return nil}
  skip,err:=reparse(p);if err!=nil{return err}
  if skip{if d.IsDir(){return filepath.SkipDir};return nil}
  if d.IsDir(){return nil}
  info,err:=d.Info();if err!=nil{return err}
  if info.Mode().IsRegular(){out=append(out,parseVideo(p,root,info))}
  return nil
 })
 return out,e
}
func createVideo(tx *sql.Tx,c candidate)(int64,error){
 if c.Code!=""{
  var id int64
  err:=tx.QueryRow("SELECT item FROM groups_media WHERE code=?",c.Code).Scan(&id)
  if err==nil{return id,nil};if err!=sql.ErrNoRows{return 0,err}
 }
 labels:="影片";if c.Code==""{labels="影片/待识别"};if c.Star{labels+=" 收藏"}
 r,e:=tx.Exec("INSERT INTO items(title,tags,note) VALUES(?,?,'')",c.Title,labels);if e!=nil{return 0,e}
 id,e:=r.LastInsertId();if e!=nil{return 0,e}
 if e=indexTags(tx,id,strings.Fields(labels));e!=nil{return 0,e}
 if c.Code!=""{if _,e=tx.Exec("INSERT INTO groups_media VALUES(?,?)",c.Code,id);e!=nil{return 0,e}}
 var values []Field
 for _,f:=range []Field{{"番号","文本",c.Code},{"标称清晰度","文本",c.Quality}}{if f.Value!=""{values=append(values,f)}}
 if e=writeValues(tx,id,strings.Fields(labels),grants{},0,"",values);e!=nil{return 0,e}
 return id,nil
}
func syncFiles(ctx context.Context,db *sql.DB,root string,files []candidate)(Summary,error){
 s:=Summary{Found:len(files)}
 tx,e:=db.BeginTx(ctx,nil);if e!=nil{return s,e};defer tx.Rollback()
 rows,e:=tx.Query("SELECT path FROM roots");if e!=nil{return s,e}
 for rows.Next(){var existing string;if e=rows.Scan(&existing);e!=nil{rows.Close();return s,e}
  a,b:=strings.ToLower(existing)+string(os.PathSeparator),strings.ToLower(root)+string(os.PathSeparator)
  if a==b{root=existing}else if strings.HasPrefix(a,b)||strings.HasPrefix(b,a){rows.Close();return s,invalid}
 }
 rows.Close();if e=rows.Err();e!=nil{return s,e}
 if _,e=tx.Exec("INSERT INTO roots(path) VALUES(?) ON CONFLICT(path) DO UPDATE SET offline=0",root);e!=nil{return s,e}
 if e=bindRoot(tx,root);e!=nil{return s,e}
 old:=map[string]Video{}
 rows,e=tx.Query("SELECT path,bytes,mtime,missing FROM videos WHERE root=?",root);if e!=nil{return s,e}
 for rows.Next(){var v Video;if e=rows.Scan(&v.Path,&v.Bytes,&v.Modified,&v.Missing);e!=nil{rows.Close();return s,e};old[strings.ToLower(v.Path)]=v}
 rows.Close();if e=rows.Err();e!=nil{return s,e}
 for _,c:=range files{
  if ctx.Err()!=nil{return s,ctx.Err()}
  key:=strings.ToLower(c.Path)
  if v,ok:=old[key];ok{
   delete(old,key)
   if v.Bytes==c.Bytes&&v.Modified==c.Modified&&!v.Missing{s.Unchanged++;continue}
   _,e=tx.Exec("UPDATE videos SET bytes=?,mtime=?,missing=0 WHERE path=?",c.Bytes,c.Modified,v.Path);s.Changed++
  }else{
   before:=int64(0)
   if c.Code!=""{if e=tx.QueryRow("SELECT count(*) FROM groups_media WHERE code=?",c.Code).Scan(&before);e!=nil{return s,e}}
   id,err:=createVideo(tx,c);if err!=nil{return s,err}
   if before==0{s.Created++}
   var result sql.Result
   result,e=tx.Exec("INSERT INTO videos(path,root,item,bytes,mtime) VALUES(?,?,?,?,?)",c.Path,root,id,c.Bytes,c.Modified)
   if e==nil{e=scanFile(tx,id,result,c.Path)}
   s.Added++
  }
  if e!=nil{return s,e}
 }
 for _,v:=range old{
  s.Missing++
  if !v.Missing{if _,e=tx.Exec("UPDATE videos SET missing=1 WHERE path=?",v.Path);e!=nil{return s,e}}
 }
 return s,tx.Commit()
}
func(l *Library) scan(token,raw string)(Summary,error){
 root,e:=cleanRoot(raw);if e!=nil{return Summary{},invalid}
 if l.cancel!=nil{return Summary{},invalid}
 ctx,cancel:=context.WithCancel(context.Background())
 l.cancel=cancel;l.owner=token
 defer func(){cancel();l.cancel=nil;l.owner=""}()
 l.Unlock()
 files,err:=walk(ctx,root)
 l.Lock()
 s,ok:=l.sessions[token]
 if !ok||ctx.Err()!=nil||!time.Now().Before(s.until){return Summary{},invalid}
 if err!=nil{
  if os.IsNotExist(err){if _,e=os.Stat(root);os.IsNotExist(e){
   r,er:=s.db.Exec("UPDATE roots SET offline=1 WHERE path=?",root)
   if er==nil{if n,_:=r.RowsAffected();n==1{return Summary{Offline:true},nil}}
  }}
  return Summary{},err
 }
 return syncFiles(ctx,s.db,root,files)
}
