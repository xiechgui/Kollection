package main

import (
 "bytes"
 "database/sql"
 "image"
 _ "image/gif"
 "net/http"
 "strings"
)

// Keep original bytes out of list and detail JSON. Only the preview is loaded in a grid.
func preparePicture(raw []byte)([]byte,string,error){
 if len(raw)>12<<20{return nil,"",invalid}
 _,format,err:=image.DecodeConfig(bytes.NewReader(raw))
 if err!=nil||(format!="png"&&format!="jpeg"&&format!="gif"){return nil,"",invalid}
 preview,err:=thumbnail(raw)
 return preview,"image/"+format,err
}

func sendPicture(w http.ResponseWriter,db *sql.DB,r Request)error{
 var data []byte
 mime:="image/jpeg"
 var err error
 if r.Op=="cover"{
  err=db.QueryRow("SELECT data FROM artwork WHERE item=? AND item NOT IN (SELECT item FROM trash)",r.Item.ID).Scan(&data)
 }else{
  err=db.QueryRow("SELECT mime,original FROM pictures WHERE item=coalesce((SELECT source FROM file_nodes WHERE file=?1 AND kind='原图'),?1) AND ?1 NOT IN (SELECT item FROM trash)",r.Focus).Scan(&mime,&data)
 }
 if err!=nil{return err}
 if mime!="image/jpeg"&&mime!="image/png"&&mime!="image/gif"{return invalid}
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.Header().Set("Content-Type",mime)
 _,err=w.Write(data)
 return err
}

type Candidate struct{
 ID int64
 Title,Tags string
}

func findTargets(db *sql.DB,exclude int64,query string)([]Candidate,error){
 q:=strings.TrimSpace(query)
 out:=[]Candidate{}
 if q==""||len(q)>512{return out,nil}
 rows,err:=db.Query(`SELECT id,title,tags FROM items WHERE id<>?1 AND id NOT IN (SELECT item FROM trash)
 AND id NOT IN (SELECT item FROM links WHERE target=?1 AND role='所属收藏')
 AND (instr(lower(title),lower(?2))>0 OR EXISTS(SELECT 1 FROM aliases WHERE item=id AND instr(lower(name),lower(?2))>0))
 ORDER BY (title=?2 COLLATE NOCASE) DESC,id DESC LIMIT 10`,exclude,q)
 if err!=nil{return nil,err}
 defer rows.Close()
 for rows.Next(){
  var c Candidate
  if err=rows.Scan(&c.ID,&c.Title,&c.Tags);err!=nil{return nil,err}
  out=append(out,c)
 }
 return out,rows.Err()
}
