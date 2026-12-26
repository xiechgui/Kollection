package main

import("database/sql";"strings")

func setAliases(db *sql.DB,r Request)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 id:=r.Focus
 v,e:=tx.Exec("UPDATE items SET rev=rev+1 WHERE id=? AND rev=? AND EXISTS(SELECT 1 FROM membership WHERE item=items.id AND path='人物/演员')",id,r.Item.Rev)
 if e!=nil{return e};if n,_:=v.RowsAffected();n!=1{return invalid}
 if _,e=tx.Exec("DELETE FROM aliases WHERE item=?",id);e!=nil{return e}
 for _,a:=range r.Aliases{
  a=strings.TrimSpace(a);if a==""||len(a)>256{return invalid}
  var n int
  if e=tx.QueryRow("SELECT count(*) FROM items JOIN membership ON id=item WHERE path='人物/演员' AND title=?",a).Scan(&n);e!=nil||n>0{return invalid}
  if _,e=tx.Exec("INSERT INTO aliases VALUES(?,?)",a,id);e!=nil{return e}
 }
 return tx.Commit()
}

func merge(db *sql.DB,r Request)error{
 a,b:=r.Focus,r.Other
 if a==b||a<1||b<1{return invalid}
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 if exists(tx,"SELECT 1 FROM file_nodes WHERE file IN (?,?)",a,b){return invalid}
 type record struct{title,note,tags,code string;actor,cover bool}
 get:=func(id,rev int64)(x record,e error){
  e=tx.QueryRow(`SELECT title,note,tags,coalesce((SELECT code FROM groups_media WHERE item=id LIMIT 1),''),
  EXISTS(SELECT 1 FROM membership WHERE item=id AND path='人物/演员'),EXISTS(SELECT 1 FROM artwork WHERE item=id)
  FROM items WHERE id=? AND rev=?`,id,rev).Scan(&x.title,&x.note,&x.tags,&x.code,&x.actor,&x.cover)
  return
 }
 x,e:=get(a,r.Item.Rev);if e!=nil{return e}
 y,e:=get(b,r.OtherRev);if e!=nil{return e}
 if x.actor!=y.actor||x.cover&&y.cover||x.code!=""&&y.code!=""&&x.code!=y.code{return invalid}
 var conflict int
 if e=tx.QueryRow(`SELECT count(*) FROM fields f JOIN fields g ON f.name=g.name WHERE f.item=? AND g.item=? AND f.name<>'观看记录' AND (f.value<>g.value OR f.kind<>g.kind)`,a,b).Scan(&conflict);e!=nil||conflict>0{return invalid}
 paths,e:=tags(x.tags+" "+y.tags);if e!=nil{return e}
 for _,q:=range []string{
  "INSERT INTO fields SELECT ?1,name,kind,value FROM fields f WHERE item=?2 AND f.name<>'观看记录' AND NOT EXISTS(SELECT 1 FROM fields g WHERE g.item=?1 AND g.name=f.name)",
  "UPDATE items SET rev=rev+1 WHERE id IN (SELECT item FROM links WHERE target=?2) AND id<>?1",
  "DELETE FROM links WHERE (item=?1 AND target=?2) OR (item=?2 AND target=?1)",
  "UPDATE links SET item=?1 WHERE item=?2",
  "UPDATE links SET target=?1 WHERE target=?2",
  "UPDATE fields SET item=?1 WHERE item=?2 AND name='观看记录'",
  "UPDATE videos SET item=?1 WHERE item=?2",
  "UPDATE groups_media SET item=?1 WHERE item=?2",
  "UPDATE artwork SET item=?1 WHERE item=?2",
  "UPDATE pictures SET item=?1 WHERE item=?2",
  "UPDATE file_nodes SET source=?1 WHERE source=?2 AND kind='原图'",
  "UPDATE assets SET item=?1,pos=pos+1+coalesce((SELECT max(pos) FROM assets WHERE item=?1),-1) WHERE item=?2",
  "UPDATE OR IGNORE presentation SET item=?1 WHERE item=?2",
  "DELETE FROM presentation WHERE item=?2",
  "UPDATE web_ids SET item=?1 WHERE item=?2",
  "UPDATE aliases SET item=?1 WHERE item=?2",
  "UPDATE items SET related=?1 WHERE related=?2",
  "DELETE FROM links WHERE item=?2 OR target=?2",
  "DELETE FROM membership WHERE item=?2 OR item=?1",
  "DELETE FROM fields WHERE item=?2",
  "DELETE FROM idx WHERE rowid=?2",
  "DELETE FROM items WHERE id=?2",
 }{if _,e=tx.Exec(q,a,b);e!=nil{return e}}
 if x.actor&&x.title!=y.title{
  if _,e=tx.Exec("INSERT INTO aliases VALUES(?,?)",y.title,a);e!=nil{return e}
 }
 if e=indexTags(tx,a,paths);e!=nil{return e}
 if exists(tx,"SELECT 1 FROM links l JOIN role_defs r ON r.name=l.role WHERE (l.item=?1 OR l.target=?1) AND r.multiple=0 GROUP BY l.item,l.role,l.target HAVING count(*)>1",a){return invalid}
 if e=prune(tx,a);e!=nil{return e}
 note:=strings.TrimSpace(x.note+"\n合并自 "+y.title+"\n"+y.note)
 if _,e=tx.Exec("UPDATE items SET tags=?,note=?,rev=rev+1 WHERE id=?",strings.Join(paths," "),note,a);e!=nil{return e}
 return tx.Commit()
}
