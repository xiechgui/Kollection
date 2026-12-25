package main

import (
 "database/sql"
 "path/filepath"
 "strings"
)

// Files have ordinary item IDs and a stable source key. Ownership is a
// managed backlink. User-defined relations may target the file independently.
func newFile(tx *sql.Tx,owner int64,kind string,source int64,title,mime string)(int64,error){
 tag:="文件/文档"
 switch {
 case kind=="视频"||strings.HasPrefix(mime,"video/"):tag="文件/视频"
 case kind=="原图"||strings.HasPrefix(mime,"image/"):tag="文件/图片"
 case strings.HasPrefix(mime,"audio/"):tag="文件/音频"
 case mime=="":tag="文件/路径引用"
 }
 r,e:=tx.Exec("INSERT INTO items(title,tags,note) VALUES(?,?,'')",title,tag)
 if e!=nil{return 0,e}
 id,e:=r.LastInsertId();if e!=nil{return 0,e}
 if e=indexTags(tx,id,[]string{tag});e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO file_nodes VALUES(?,?,?)",id,kind,source);e!=nil{return 0,e}
 if _,e=tx.Exec("INSERT INTO links(item,role,target) VALUES(?,'所属收藏',?)",id,owner);e!=nil{return 0,e}
 if e=fillRequired(tx,id,0,"");e!=nil{return 0,e}
 return id,nil
}
func scanFile(tx *sql.Tx,owner int64,r sql.Result,path string)error{
 source,e:=r.LastInsertId();if e!=nil{return e}
 _,e=newFile(tx,owner,"视频",source,filepath.Base(path),"")
 return e
}
func detach(tx *sql.Tx,file int64)error{
 if _,e:=tx.Exec("DELETE FROM links WHERE item=? AND role='所属收藏'",file);e!=nil{return e}
 _,e:=tx.Exec("UPDATE items SET rev=rev+1 WHERE id=?",file)
 return e
}
func newOriginal(tx *sql.Tx,owner int64,title string,preview []byte)error{
 var old int64
 e:=tx.QueryRow("SELECT file FROM file_nodes WHERE kind='原图' AND source=?",owner).Scan(&old)
 if e==nil{
  if err:=detach(tx,old);err!=nil{return err}
  if _,err:=tx.Exec("UPDATE pictures SET item=? WHERE item=?",old,owner);err!=nil{return err}
  if _,err:=tx.Exec("UPDATE file_nodes SET source=file WHERE file=?",old);err!=nil{return err}
 }else if e!=sql.ErrNoRows{return e}
 id,e:=newFile(tx,owner,"原图",owner,"原图 · "+title,"")
 if e!=nil{return e}
 _,e=tx.Exec("INSERT INTO artwork VALUES(?,?)",id,preview)
 return e
}
func detachAssets(tx *sql.Tx,owner int64)error{
 rows,e:=tx.Query("SELECT f.file FROM assets a JOIN file_nodes f ON f.kind='附件' AND f.source=a.id WHERE a.item=? AND a.pos=-1",owner);if e!=nil{return e}
 var ids []int64
 for rows.Next(){var id int64;if e=rows.Scan(&id);e!=nil{rows.Close();return e};ids=append(ids,id)}
 rows.Close();if rows.Err()!=nil{return rows.Err()}
 for _,id:=range ids{
  if e=detach(tx,id);e!=nil{return e}
  if _,e=tx.Exec("UPDATE assets SET item=?,pos=0 WHERE id=(SELECT source FROM file_nodes WHERE file=?)",id,id);e!=nil{return e}
 }
 return nil
}
