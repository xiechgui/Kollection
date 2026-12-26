package main

import (
 "database/sql"
 "net/http"
 "path/filepath"
 "strings"
)

type Asset struct{
 ID,Bytes int64
 Name,Path,Mime string
 Data []byte `json:",omitempty"`
}

var mediaTypes=map[string]string{
 ".jpg":"image/jpeg",".jpeg":"image/jpeg",".png":"image/png",".gif":"image/gif",
 ".mp4":"video/mp4",".m4v":"video/mp4",".mov":"video/quicktime",".mkv":"video/x-matroska",".webm":"video/webm",".avi":"video/x-msvideo",
 ".mp3":"audio/mpeg",".m4a":"audio/mp4",".flac":"audio/flac",".ogg":"audio/ogg",".wav":"audio/wav",".aac":"audio/aac",".opus":"audio/ogg",
 ".pdf":"application/pdf",".epub":"application/epub+zip",".mobi":"application/octet-stream",".azw3":"application/octet-stream",
 ".txt":"text/plain",".md":"text/plain",
}

// nil keeps the collection intact. A non-nil slice is the entire requested order.
// Existing IDs are only valid within this item, after its revision check.
func writeAssets(tx *sql.Tx,item int64,assets []Asset)error{
 if assets==nil{return nil}
 if len(assets)>100{return invalid}
 if _,err:=tx.Exec("UPDATE assets SET pos=-1 WHERE item=?",item);err!=nil{return err}
 total:=0
 for pos,a:=range assets{
  if a.ID!=0{
   result,err:=tx.Exec("UPDATE assets SET pos=? WHERE item=? AND id=? AND pos=-1",pos,item,a.ID)
   if err!=nil{return err}
   if n,e:=result.RowsAffected();e!=nil||n!=1{return invalid}
   continue
  }
  var thumb []byte
  var mime string
  if a.Path!=""{
   // A local reference is inert metadata. Do not open it or even stat it.
   if len(a.Data)!=0||len(a.Path)>4096||!filepath.IsAbs(a.Path)||len(filepath.VolumeName(a.Path))!=2||strings.ContainsAny(a.Path,"\x00\r\n"){return invalid}
   a.Name=filepath.Base(a.Path)
  }else{
   total+=len(a.Data)
   mime=mediaTypes[strings.ToLower(filepath.Ext(a.Name))]
   if mime==""||len(a.Data)==0||len(a.Data)>32<<20||total>48<<20{return invalid}
   if strings.HasPrefix(mime,"image/"){
    var err error
    thumb,mime,err=preparePicture(a.Data)
    if err!=nil{return err}
   }
  }
  if len(a.Name)>768||strings.TrimSpace(a.Name)==""||strings.ContainsAny(a.Name,"/\\:\x00\r\n"){return invalid}
  res,err:=tx.Exec("INSERT INTO assets(item,pos,name,path,mime,data,thumb) VALUES(?,?,?,?,?,?,?)",item,pos,a.Name,a.Path,mime,a.Data,thumb);if err!=nil{return err}
  key,err:=res.LastInsertId();if err!=nil{return err}
  if _,err=newFile(tx,item,"附件",key,a.Name,mime);err!=nil{return err}
 }
 return detachAssets(tx,item)
}

func sendAsset(w http.ResponseWriter,db *sql.DB,r Request)error{
 var data []byte
 var mime string
 var err error
 if r.Kind=="thumb"{
  mime="image/jpeg"
  err=db.QueryRow("SELECT thumb FROM assets WHERE (item=?1 OR id=(SELECT source FROM file_nodes WHERE file=?1 AND kind='附件')) AND id=?2 AND ?1 NOT IN (SELECT item FROM trash)",r.Focus,r.Cursor).Scan(&data)
 }else{
  err=db.QueryRow("SELECT mime,data FROM assets WHERE (item=?1 OR id=(SELECT source FROM file_nodes WHERE file=?1 AND kind='附件')) AND id=?2 AND path='' AND ?1 NOT IN (SELECT item FROM trash)",r.Focus,r.Cursor).Scan(&mime,&data)
 }
 if err!=nil||len(data)==0{return invalid}
 allowed:=false
 for _,m:=range mediaTypes{if m==mime{allowed=true;break}}
 if !allowed{return invalid}
 w.Header().Set("Content-Type",mime)
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.Header().Set("Content-Disposition","attachment")
 _,err=w.Write(data)
 return err
}
