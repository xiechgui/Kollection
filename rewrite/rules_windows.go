package main

import (
 "database/sql"
 "strings"
)

func changeRule(db *sql.DB,op string,r Rule)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 if managedOwner(strings.TrimSpace(r.Name))!=""||r.Role=="所属收藏"||op=="dropTag"&&(r.Path=="文件"||r.Path=="文件/视频"||r.Path==profileTag){return invalid}
 if r.Path!=""&&!validPath(r.Path){return invalid}
 switch op{
 case "defineTag":
  if r.Path==""{return invalid}
  e=registerPaths(tx,[]string{r.Path})
 case "defineRole":
  e=bindRole(tx,r)
 case "defineProperty":
  e=bind(tx,r)
  if e==nil&&r.Required&&r.Role!=""&&exists(tx,"SELECT 1 FROM links WHERE role=? AND id NOT IN (SELECT edge FROM edge_values WHERE name=? AND trim(value)<>'')",r.Role,r.Name){
   if r.Initial==""{return invalid}
   if _,e=tx.Exec("INSERT INTO edge_values SELECT id,?,?,? FROM links WHERE role=? AND id NOT IN (SELECT edge FROM edge_values WHERE name=?)",r.Name,r.Kind,r.Initial,r.Role,r.Name);e!=nil{return e}
   _,e=tx.Exec("UPDATE items SET rev=rev+1 WHERE id IN (SELECT item FROM links WHERE role=?)",r.Role)
  }
 case "dropProperty":
  if r.Role!=""{
   if r.Path!=""{return invalid}
   if _,e=tx.Exec("UPDATE items SET rev=rev+1 WHERE id IN (SELECT item FROM links WHERE role=?)",r.Role);e!=nil{return e}
   if _,e=tx.Exec("DELETE FROM edge_values WHERE name=? AND edge IN (SELECT id FROM links WHERE role=?)",r.Name,r.Role);e!=nil{return e}
  }
  _,e=tx.Exec("DELETE FROM bindings WHERE path=? AND role=? AND name=?",r.Path,r.Role,r.Name)
 case "dropRole":
  _,e=tx.Exec("DELETE FROM tag_roles WHERE path=? AND role=?",r.Path,r.Role)
 case "dropTag":
  if r.Path==""||exists(tx,"SELECT 1 FROM tag_defs WHERE parent=(SELECT id FROM tag_defs WHERE path=?)",r.Path)||exists(tx,"SELECT 1 FROM role_defs WHERE target_tag=?",r.Path){return invalid}
  for _,q:=range []string{"DELETE FROM bindings WHERE path=?","DELETE FROM tag_roles WHERE path=?","DELETE FROM tag_defs WHERE path=?"}{
   if _,e=tx.Exec(q,r.Path);e!=nil{return e}
  }
 default:return invalid
 }
 if e!=nil{return e}
 if r.Path!=""&&op!="defineTag"&&op!="defineRole"{
  rows,err:=tx.Query("SELECT i.id,i.tags FROM items i JOIN membership m ON m.item=i.id WHERE m.path=?",r.Path)
  if err!=nil{return err}
  affected:=map[int64]string{}
  for rows.Next(){var id int64;var raw string;if err=rows.Scan(&id,&raw);err!=nil{rows.Close();return err};affected[id]=raw}
  rows.Close();if rows.Err()!=nil{return rows.Err()}
  for id,raw:=range affected{
   if op=="dropTag"{
    var keep []string
    for _,path:=range strings.Fields(raw){if path!=r.Path{keep=append(keep,path)}}
    if _,e=tx.Exec("DELETE FROM membership WHERE item=?",id);e!=nil{return e}
    if e=indexTags(tx,id,keep);e!=nil{return e}
    raw=strings.Join(keep," ")
   }
   if _,e=tx.Exec("UPDATE items SET tags=?,rev=rev+1 WHERE id=?",raw,id);e!=nil{return e}
   if e=prune(tx,id);e!=nil{return e}
  }
 }
 if _,e=tx.Exec(`DELETE FROM role_defs WHERE name NOT IN(SELECT role FROM tag_roles);
 DELETE FROM bindings WHERE role<>'' AND role NOT IN (SELECT name FROM role_defs);
 DELETE FROM prop_defs WHERE name NOT IN (SELECT name FROM bindings);`);e!=nil{return e}
 return tx.Commit()
}
