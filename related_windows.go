package main

import (
 "database/sql"
 "strings"
)

// RelatedInput is a write instruction. Only normal items, links and edge
// values are persisted. The same transaction covers both ends.
type RelatedInput struct{
 Role,Tag,Title string
 Fields []Field
}

func insertItem(tx *sql.Tx,i Item)(int64,error){
 r,e:=tx.Exec("INSERT INTO items(title,tags,note) VALUES(?,?,?)",i.Title,i.Tags,i.Note)
 if e!=nil{return 0,e}
 return r.LastInsertId()
}
func createTagged(tx *sql.Tx,i Item)(int64,error){
 i.Title=strings.TrimSpace(i.Title)
 paths,e:=tags(i.Tags)
 if e!=nil||len(paths)==0||len(paths)>100||i.Title==""{return 0,invalid}
 i.Tags=strings.Join(paths," ")
 id,e:=insertItem(tx,i);if e!=nil{return 0,e}
 if e=indexTags(tx,id,paths);e!=nil{return 0,e}
 if e=writeValues(tx,id,paths,grants{},0,"",i.Fields);e!=nil{return 0,e}
 return id,nil
}
func resolveRelated(tx *sql.Tx,i *Item,old grants)error{
 if len(i.RelatedItems)>64{return invalid}
 for _,v:=range i.RelatedItems{
  name,path,role:=strings.TrimSpace(v.Title),strings.TrimSpace(v.Tag),strings.TrimSpace(v.Role)
  if name==""||len(name)>1024||role==""||!validPath(path)||len(v.Fields)>100{return invalid}
  if old.roles[role]&&!exists(tx,"SELECT 1 FROM active_roles WHERE item=? AND role=?",i.ID,role){return invalid}
  // An ambiguous name must be resolved explicitly in the editor.
  rows,e:=tx.Query("SELECT i.id FROM items i JOIN membership m ON m.item=i.id WHERE m.path=? AND i.id<>? AND i.id NOT IN (SELECT item FROM trash) AND (i.title=? OR EXISTS(SELECT 1 FROM aliases a WHERE a.item=i.id AND a.name=?)) LIMIT 2",path,i.ID,name,name)
  if e!=nil{return e}
  var id int64
  for rows.Next(){
   if id!=0{rows.Close();return invalid}
   if e=rows.Scan(&id);e!=nil{rows.Close();return e}
  }
  rows.Close();if e=rows.Err();e!=nil{return e}
  if id==0{
   id,e=createTagged(tx,Item{Title:name,Tags:path});if e!=nil{return e}
  }
  found:=false
  for _,l:=range i.Links{if l.Role==role&&l.Target==id&&len(v.Fields)==0{found=true;break}}
  if !found{i.Links=append(i.Links,Link{Role:role,Target:id,Fields:v.Fields})}
 }
 if len(i.Links)>100{return invalid}
 return nil
}
