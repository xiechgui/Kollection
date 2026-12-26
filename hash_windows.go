package main
import("context";"crypto/sha256";"database/sql";"fmt";"os";"io";"time")
func digest(ctx context.Context,path string)(string,error){
 file,e:=os.Open(path);if e!=nil{return "",e};defer file.Close()
 h:=sha256.New();buf:=make([]byte,1024*1024)
 for{if ctx.Err()!=nil{return "",ctx.Err()};n,e:=file.Read(buf);h.Write(buf[:n]);if e==io.EOF{break};if e!=nil{return "",e}}
 return fmt.Sprintf("%x",h.Sum(nil)),nil
}
func(l *Library) hashNext(t string,j Work)(ProbeReply,error){
 db:=l.sessions[t].db
 var id,b,m int64;var path string
 e:=db.QueryRow(`SELECT v.rowid,v.path,v.bytes,v.mtime FROM videos v JOIN roots r ON r.path=v.root
 WHERE v.rowid>? AND v.root=? AND r.offline=0 AND v.missing=0 AND v.bytes>0
 AND EXISTS(SELECT 1 FROM videos w WHERE w.bytes=v.bytes AND w.rowid<>v.rowid)
 AND NOT EXISTS(SELECT 1 FROM fingerprints f WHERE f.video=v.rowid AND f.bytes=v.bytes AND f.stamp=v.mtime)
 ORDER BY v.rowid LIMIT 1`,j.Cursor,j.Root).Scan(&id,&path,&b,&m)
 if e==sql.ErrNoRows{return ProbeReply{Status:"done"},nil};if e!=nil{return ProbeReply{},e}
 ctx,cancel:=context.WithCancel(context.Background());l.cancel=cancel;l.owner=t
 defer func(){cancel();l.cancel=nil;l.owner=""}()
 l.Unlock()
 var sum string
 if validFile(path,b,m){sum,e=digest(ctx,path)}else{e=invalid}
 good:=e==nil&&validFile(path,b,m)
 l.Lock()
 if curr,ok:=l.sessions[t];!ok||ctx.Err()!=nil||time.Now().After(curr.until){return ProbeReply{},invalid}
 if !good{return ProbeReply{Cursor:id,Status:"failed"},nil}
 _,e=db.Exec("INSERT OR REPLACE INTO fingerprints VALUES(?,?,?,?)",id,b,m,sum)
 return ProbeReply{Cursor:id,Status:"ok"},e
}
type Duplicate struct{ID,Item,Bytes int64;Path,Hash string}
func duplicates(db *sql.DB)([]Duplicate,error){
 rows,e:=db.Query(`WITH hits AS (SELECT v.rowid as id,v.item,v.bytes,v.path,f.hash FROM videos v JOIN fingerprints f ON f.video=v.rowid AND f.stamp=v.mtime AND f.bytes=v.bytes JOIN roots r ON r.path=v.root WHERE v.missing=0 AND r.offline=0)
 SELECT * FROM hits WHERE hash IN (SELECT hash FROM hits GROUP BY hash HAVING count(*)>1) ORDER BY hash,path`)
 if e!=nil{return nil,e};defer rows.Close()
 out:=[]Duplicate{}
 for rows.Next(){var d Duplicate;if e=rows.Scan(&d.ID,&d.Item,&d.Bytes,&d.Path,&d.Hash);e!=nil{return nil,e};out=append(out,d)}
 return out,rows.Err()
}
