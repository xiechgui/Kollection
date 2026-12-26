package main

import (
 "database/sql"
 "encoding/json"
 "errors"
 "strconv"
 "strings"
)

type Field struct{ Name, Kind, Value string }
type Link struct{ Role string; Target int64; Title string; ID int64; Fields []Field }
type Criteria struct{ Tree *Condition; Exact bool; EdgeName,EdgeValue string; FieldName,FieldValue,Role string; Favorite bool;Rating int;State string; Exclude,Studio,Cover,Codec,Status string; From,To,Width int; FPS float64 }
type Actor struct{ ID int64; Name string; Count int }
type Result struct{ Rules map[string]string; Selected []Selection; Actors []Actor; Roots []string; Items []Item; Tags []string; Total int }
var invalid=errors.New("invalid or stale item")

func tags(raw string)([]string,error){
 seen:=map[string]bool{}
 paths:=[]string{}
 for _,path:=range strings.Fields(strings.NewReplacer("，"," ",","," ").Replace(raw)){
  if seen[path]{continue}
  parts:=strings.Split(path,"/")
  if len(parts)>12{return nil,invalid}
  for _,p:=range parts{if p==""{return nil,invalid}}
  paths=append(paths,path);seen[path]=true
 }
 return paths,nil
}
func indexTags(tx *sql.Tx,id int64,paths []string)error{
 if err:=registerPaths(tx,paths);err!=nil{return err}
 for _,path:=range paths{
  parts:=strings.Split(path,"/")
  for n:=range parts{
   if _,e:=tx.Exec("INSERT OR IGNORE INTO membership(item,path) VALUES(?,?)",id,strings.Join(parts[:n+1],"/"));e!=nil{return e}
  }
 }
 return nil
}
func upgrade(db *sql.DB)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 var version int
 if e=tx.QueryRow("PRAGMA user_version").Scan(&version);e!=nil{return e}
 if version==3{return tx.Commit()};if version!=0{return invalid}
 _,e=tx.Exec(`ALTER TABLE items ADD COLUMN rev INTEGER NOT NULL DEFAULT 1;
 CREATE TABLE membership(item INTEGER,path TEXT,PRIMARY KEY(item,path));
 CREATE INDEX tag_lookup ON membership(path,item);
 CREATE TABLE fields(item INTEGER NOT NULL,name TEXT NOT NULL,kind TEXT NOT NULL,value TEXT NOT NULL);
 CREATE INDEX item_fields ON fields(item,name);
 CREATE TABLE links(id INTEGER PRIMARY KEY AUTOINCREMENT,item INTEGER NOT NULL,role TEXT NOT NULL,target INTEGER NOT NULL);
 CREATE INDEX outgoing ON links(item,role,target);
 CREATE INDEX incoming ON links(target);
 INSERT INTO links(item,role,target) SELECT id,'关联',related FROM items WHERE related IS NOT NULL;
 CREATE TRIGGER update_idx AFTER UPDATE ON items BEGIN
 UPDATE idx SET title=new.title,tags=new.tags,note=new.note WHERE rowid=new.id; END;
 PRAGMA user_version=3;`+catalogDDL+projectedDDL)
 if e!=nil{return e}
 if e=seedCatalog(tx);e!=nil{return e}
 rows,e:=tx.Query("SELECT id,tags FROM items");if e!=nil{return e}
 old:=map[int64]string{}
 for rows.Next(){var id int64;var raw string;if e=rows.Scan(&id,&raw);e!=nil{rows.Close();return e};old[id]=raw}
 rows.Close();if e=rows.Err();e!=nil{return e}
 for id,raw:=range old{p,err:=tags(raw);if err!=nil{p=strings.Fields(raw)};if e=indexTags(tx,id,p);e!=nil{return e}}
 return tx.Commit()
}
func save(db *sql.DB,i Item)error{return saveBundle(db,i,nil,nil)}
func saveBundle(db *sql.DB,i Item,raw []byte,files []Asset)error{
 return commitBundle(db,i,raw,files,true)
}
func commitBundle(db *sql.DB,i Item,raw []byte,files []Asset,notify bool)error{
 created:=i.ID==0
 var preview []byte
 var mime string
 if len(raw)>0{
  var err error
  if preview,mime,err=preparePicture(raw);err!=nil{return err}
 }
 i.Title=strings.TrimSpace(i.Title)
 paths,e:=tags(i.Tags)
 if e!=nil||i.Title==""||len(paths)>100||len(i.Fields)>500||len(i.Links)>100{return invalid}
 i.Tags=strings.Join(paths," ")
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 old,e:=previous(tx,i.ID);if e!=nil{return e}
 if i.ID==0{
  r,err:=tx.Exec("INSERT INTO items(title,tags,note) VALUES(?,?,?)",i.Title,i.Tags,i.Note)
  if err!=nil{return err};i.ID,e=r.LastInsertId();if e!=nil{return e}
 }else{
  r,err:=tx.Exec("UPDATE items SET title=?,tags=?,note=?,related=NULL,rev=rev+1 WHERE id=? AND rev=? AND id NOT IN (SELECT item FROM trash)",i.Title,i.Tags,i.Note,i.ID,i.Rev)
  if err!=nil{return err};if n,_:=r.RowsAffected();n!=1{return invalid}
  if _,e=tx.Exec("DELETE FROM membership WHERE item=?",i.ID);e!=nil{return e}
  if _,e=tx.Exec("DELETE FROM fields WHERE item=? AND name<>'观看记录'",i.ID);e!=nil{return e}
 }
 if exists(tx,"SELECT 1 FROM file_nodes WHERE file=?",i.ID)&&(len(raw)>0||files!=nil){return invalid}
 if len(raw)>0{
  if e=newOriginal(tx,i.ID,i.Title,preview);e!=nil{return e}
  if _,e=tx.Exec("INSERT OR REPLACE INTO pictures(item,mime,original) VALUES(?,?,?)",i.ID,mime,raw);e!=nil{return e}
  if _,e=tx.Exec("INSERT OR REPLACE INTO artwork(item,data) VALUES(?,?)",i.ID,preview);e!=nil{return e}
 }
 if e=writeAssets(tx,i.ID,files);e!=nil{return e}
 if e=writeDisplay(tx,i);e!=nil{return e}
 if e=indexTags(tx,i.ID,paths);e!=nil{return e}
 if _,e=tx.Exec("DELETE FROM fields WHERE item=?1 AND name='观看记录' AND NOT EXISTS(SELECT 1 FROM membership WHERE item=?1 AND path='个人记录')",i.ID);e!=nil{return e}
 if e=writeValues(tx,i.ID,paths,old,0,"",i.Fields);e!=nil{return e}
 for _,f:=range i.Fields{
  if strings.TrimSpace(f.Name)=="来源链接"&&exists(tx,"SELECT 1 FROM fields WHERE item=? AND name='来源链接' AND value=?",i.ID,f.Value){
   if e=addWebID(tx,i.ID,f.Value,false);e!=nil{return e}
  }
 }
 if e=attachIDs(tx,i.ID,i.External);e!=nil{return e}
 if len(i.Cast)>64{return invalid}
 for _,name:=range i.Cast{
  name=strings.TrimSpace(name);if name==""||len(name)>256{return invalid}
  var target int64
  err:=tx.QueryRow("SELECT id FROM items JOIN membership ON item=id WHERE path='人物/演员' AND id NOT IN (SELECT item FROM trash) AND (title=?1 OR id IN (SELECT item FROM aliases WHERE name=?1)) ORDER BY id LIMIT 1",name).Scan(&target)
  if err==sql.ErrNoRows{
   r,err:=tx.Exec("INSERT INTO items(title,tags,note) VALUES(?,'人物/演员','')",name);if err!=nil{return err}
   target,err=r.LastInsertId();if err!=nil{return err}
   if err=indexTags(tx,target,[]string{"人物/演员"});err!=nil{return err}
  }else if err!=nil{return err}
  found:=false;for _,v:=range i.Links{if v.Role=="演员"&&v.Target==target{found=true}}
  if !found{i.Links=append(i.Links,Link{Role:"演员",Target:target})}
 }
 if e=writeLinks(tx,i,paths,old);e!=nil{return e}
 if created&&notify{if e=createdEvents(tx,i);e!=nil{return e}}
 return tx.Commit()
}
func collect(db *sql.DB,private bool,r Request,out *Result)error{
 if private{
  actors,e:=db.Query("SELECT t.id,t.title,count(DISTINCT l.item) FROM links l JOIN items t ON t.id=l.target WHERE l.role='演员' AND l.item NOT IN(SELECT item FROM trash) AND t.id NOT IN(SELECT item FROM trash) GROUP BY t.id ORDER BY 3 DESC,t.title");if e!=nil{return e}
  for actors.Next(){var a Actor;if e=actors.Scan(&a.ID,&a.Name,&a.Count);e!=nil{actors.Close();return e};out.Actors=append(out.Actors,a)}
  actors.Close();if e=actors.Err();e!=nil{return e}
  roots,err:=db.Query("SELECT path FROM roots ORDER BY path");if err!=nil{return err}
  for roots.Next(){var p string;if err=roots.Scan(&p);err!=nil{roots.Close();return err};out.Roots=append(out.Roots,p)}
  roots.Close();if err=roots.Err();err!=nil{return err}
 }
 rows,e:=db.Query("SELECT DISTINCT path FROM membership WHERE item NOT IN(SELECT item FROM trash) ORDER BY path");if e!=nil{return e}
 for rows.Next(){var p string;if e=rows.Scan(&p);e!=nil{rows.Close();return e};out.Tags=append(out.Tags,p)}
 rows.Close();if e=rows.Err();e!=nil{return e}
 filter:=` FROM items i WHERE (?3=0 OR EXISTS(SELECT 1 FROM links x WHERE x.item=i.id AND x.role='演员' AND x.target=?3)) AND (?1='' OR EXISTS(SELECT 1 FROM membership WHERE item=i.id AND path=?1))
 AND (?2='' OR instr(lower(i.title||' '||i.tags||' '||i.note),lower(?2))>0
 OR EXISTS(SELECT 1 FROM assets WHERE (item=i.id OR id=(SELECT source FROM file_nodes WHERE file=i.id AND kind='附件')) AND instr(lower(name||' '||path),lower(?2))>0)
 OR EXISTS(SELECT 1 FROM aliases WHERE item=i.id AND instr(lower(name),lower(?2))>0)
 OR EXISTS(SELECT 1 FROM links l JOIN aliases a ON a.item=l.target WHERE l.item=i.id AND instr(lower(a.name),lower(?2))>0)
 OR EXISTS(SELECT 1 FROM videos WHERE item=i.id AND instr(lower(path),lower(?2))>0)
 OR EXISTS(SELECT 1 FROM videos v JOIN technical t ON t.path=v.path AND t.bytes=v.bytes AND t.stamp=v.mtime WHERE v.item=i.id AND instr(lower(json_extract(t.info,'$.Codec')||' '||json_extract(t.info,'$.Width')||'x'||json_extract(t.info,'$.Height')||' '||json_extract(t.info,'$.Pixel')),lower(replace(?2,'×','x')))>0)
 OR EXISTS(SELECT 1 FROM searchable_fields WHERE item=i.id AND instr(lower(name||' '||value),lower(?2))>0)
 OR EXISTS(SELECT 1 FROM links l JOIN edge_values ev ON ev.edge=l.id WHERE l.item=i.id AND instr(lower(ev.name||' '||ev.value),lower(?2))>0)
 OR EXISTS(SELECT 1 FROM links l JOIN items t ON t.id=l.target WHERE l.item=i.id AND instr(lower(l.role||' '||t.title),lower(?2))>0))`
 // Keep file resources in the file browser unless directly selected by tag or ID.
 if r.Focus==0&&!r.Bin&&r.Tag==""&&!r.Criteria.Favorite{filter+=" AND i.id NOT IN (SELECT file FROM file_nodes)"}
 if r.Focus>0{filter+=" AND i.id="+strconv.FormatInt(r.Focus,10)}
 if r.Bin{filter+=" AND i.id IN (SELECT item FROM trash)"}else{filter+=" AND i.id NOT IN (SELECT item FROM trash)"}
 if r.Wall{filter+=" AND EXISTS(SELECT 1 FROM videos WHERE item=i.id)"}
 c:=r.Criteria
 filter+=` AND (?4='' OR NOT EXISTS(SELECT 1 FROM membership WHERE item=i.id AND path=?4))
 AND (?5='' OR EXISTS(SELECT 1 FROM fields WHERE item=i.id AND name='片商' AND instr(lower(value),lower(?5))>0))
 AND ((?6=0 AND ?7=0) OR EXISTS(SELECT 1 FROM fields WHERE item=i.id AND name='发行日期' AND substr(value,1,4) GLOB '[0-9][0-9][0-9][0-9]' AND CAST(substr(value,1,4) AS INTEGER) BETWEEN ?6 AND CASE WHEN ?7=0 THEN 9999 ELSE ?7 END))
 AND (?8='' OR (?8='yes')=EXISTS(SELECT 1 FROM artwork WHERE item=i.id))
 AND ((?9='' AND ?10=0 AND ?11=0 AND ?12='') OR EXISTS(
 SELECT 1 FROM videos v JOIN roots z ON z.path=v.root
 LEFT JOIN technical t ON t.path=v.path AND t.stamp=v.mtime AND t.bytes=v.bytes
 WHERE (v.item=i.id OR v.rowid=(SELECT source FROM file_nodes WHERE file=i.id AND kind='视频'))
 AND (?9='' OR lower(json_extract(t.info,'$.Codec'))=lower(?9))
 AND (?10=0 OR json_extract(t.info,'$.Width')>=?10)
 AND (?11=0 OR json_extract(t.info,'$.FPS')>=?11)
 AND (?12='' OR (?12='online' AND v.missing=0 AND z.offline=0) OR (?12='offline' AND z.offline=1) OR (?12='missing' AND v.missing=1 AND z.offline=0) OR (?12='todo' AND t.path IS NULL))
 ))`
 args:=[]any{r.Tag,r.Query,r.Actor,c.Exclude,c.Studio,c.From,c.To,c.Cover,c.Codec,c.Width,c.FPS,c.Status}
 if c.Tree!=nil{
  q:=queryPlan{};clause,err:=q.build(*c.Tree,"i","",0);if err!=nil{return err}
  filter+=" AND "+clause;args=append(args,q.args...)
 }
 if c.FieldName!=""||c.FieldValue!=""{
  filter+=" AND EXISTS(SELECT 1 FROM searchable_fields WHERE item=i.id AND (?='' OR name=? COLLATE NOCASE) AND instr(lower(value),lower(?))>0)"
  if c.Exact{filter=strings.Replace(filter,"instr(lower(value),lower(?))>0","value=? COLLATE NOCASE",1)}
  args=append(args,c.FieldName,c.FieldName,c.FieldValue)
 }
 if c.EdgeName!=""||c.EdgeValue!=""{
  filter+=" AND EXISTS(SELECT 1 FROM links l JOIN edge_values v ON v.edge=l.id WHERE l.item=i.id AND (?='' OR l.role=?) AND (?='' OR v.name=?) AND instr(lower(v.value),lower(?))>0)"
  args=append(args,c.Role,c.Role,c.EdgeName,c.EdgeName,c.EdgeValue)
 }
 if c.Role!=""{filter+=" AND EXISTS(SELECT 1 FROM links WHERE item=i.id AND role=? COLLATE NOCASE)";args=append(args,c.Role)}
 if c.Favorite{filter+=" AND EXISTS(SELECT 1 FROM fields WHERE item=i.id AND name='星标' AND value='是')"}
 if c.Rating>0{filter+=" AND EXISTS(SELECT 1 FROM fields WHERE item=i.id AND name='个人评分' AND CAST(value AS INTEGER)>=?)";args=append(args,c.Rating)}
 if c.State!=""{filter+=" AND EXISTS(SELECT 1 FROM fields WHERE item=i.id AND name='观看状态' AND value=?)";args=append(args,c.State)}
 if r.Op=="matches"{
  hits,e:=db.Query("SELECT i.id,i.rev"+filter+" ORDER BY i.id",args...);if e!=nil{return e};defer hits.Close()
  for hits.Next(){var v Selection;if e=hits.Scan(&v.ID,&v.Rev);e!=nil{return e};out.Selected=append(out.Selected,v)}
  return hits.Err()
 }
 var count int
 if e=db.QueryRow("SELECT count(*)"+filter,args...).Scan(&count);e!=nil{return e}
 offset:=max(0,r.Offset-out.Total);out.Total+=count
 if offset>=count||len(out.Items)>=30{return nil}
 keys:=[]string{"i.id","i.title COLLATE NOCASE","i.tags","coalesce((SELECT CAST(value AS INTEGER) FROM fields WHERE item=i.id AND name='个人评分'),0)","(SELECT count(*) FROM videos WHERE item=i.id)+EXISTS(SELECT 1 FROM pictures WHERE item=coalesce((SELECT source FROM file_nodes WHERE file=i.id AND kind='原图'),i.id))+(SELECT count(*) FROM assets WHERE (item=i.id OR id=(SELECT source FROM file_nodes WHERE file=i.id AND kind='附件')))","coalesce((SELECT sum(bytes) FROM videos WHERE item=i.id),0)+coalesce((SELECT length(original) FROM pictures WHERE item=coalesce((SELECT source FROM file_nodes WHERE file=i.id AND kind='原图'),i.id)),0)+coalesce((SELECT sum(length(data)) FROM assets WHERE (item=i.id OR id=(SELECT source FROM file_nodes WHERE file=i.id AND kind='附件'))),0)"}
 if r.Sort<0||r.Sort>=len(keys){return invalid}
 order:=keys[r.Sort];if !r.Asc{order+=" DESC"}
 rows,e=db.Query(`SELECT i.id,i.rev,i.title,i.tags,i.note,
 coalesce((SELECT w.body FROM membership m JOIN tag_views w ON w.path=m.path WHERE m.item=i.id ORDER BY length(m.path)-length(replace(m.path,'/','')) DESC,m.path LIMIT 1),'null'),
 coalesce((SELECT kind FROM file_nodes WHERE file=i.id),''),coalesce((SELECT body FROM presentation WHERE item=i.id),'null'),
 (SELECT json_group_array(json_object('ID',id,'Name',name,'Path',path,'Mime',mime,'Bytes',bytes)) FROM (SELECT id,name,path,mime,coalesce(length(data),0) AS bytes FROM assets WHERE (item=i.id OR id=(SELECT source FROM file_nodes WHERE file=i.id AND kind='附件')) ORDER BY pos,id)),
 coalesce((SELECT CAST(value AS INTEGER) FROM fields WHERE item=i.id AND name='个人评分'),0),coalesce((SELECT value FROM fields WHERE item=i.id AND name='观看状态'),''),EXISTS(SELECT 1 FROM fields WHERE item=i.id AND name='星标' AND value='是'),
 (SELECT json_group_array(stamp) FROM (SELECT value AS stamp FROM fields WHERE item=i.id AND name='观看记录' ORDER BY rowid DESC LIMIT 50)),EXISTS(SELECT 1 FROM artwork WHERE item=i.id),coalesce((SELECT length(original) FROM pictures WHERE item=coalesce((SELECT source FROM file_nodes WHERE file=i.id AND kind='原图'),i.id)),0),
 (SELECT json_group_array(json_object('Second',coalesce((SELECT second FROM frames WHERE video=v.rowid AND stamp=v.mtime AND bytes=v.bytes),-1),'Label',coalesce((SELECT label FROM variants WHERE video=v.rowid),''),'ID',v.rowid,'Info',json(t.info),'Path',v.path,'Bytes',v.bytes,'Missing',json(CASE WHEN v.missing THEN 'true' ELSE 'false' END),'Offline',json(CASE WHEN r.offline THEN 'true' ELSE 'false' END))) FROM videos v JOIN roots r ON r.path=v.root LEFT JOIN technical t ON t.path=v.path AND t.bytes=v.bytes AND t.stamp=v.mtime WHERE v.item=i.id OR v.rowid=(SELECT source FROM file_nodes WHERE file=i.id AND kind='视频')),
 (SELECT json_group_array(json_object('Site',site,'Kind',kind,'Key',code)) FROM web_ids WHERE item=i.id AND href=''),
 (SELECT json_group_array(json_object('Name',name,'Kind',kind,'Value',value)) FROM (SELECT * FROM fields WHERE item=i.id AND name<>'观看记录' ORDER BY rowid)),
 (SELECT json_group_array(json_object('Name',name,'Kind',kind,'Value',value)) FROM file_properties WHERE item=i.id),
 (SELECT json_group_array(json_object('ID',edge_id,'Role',role,'Target',target,'Title',title,'Fields',json((SELECT json_group_array(json_object('Name',name,'Kind',kind,'Value',value)) FROM edge_values WHERE edge=edge_id)))) FROM (SELECT l.id AS edge_id,l.role,l.target,t.title FROM links l JOIN items t ON t.id=l.target WHERE l.item=i.id ORDER BY l.rowid))`+filter+" ORDER BY "+order+",i.id DESC LIMIT ? OFFSET ?",append(args,30-len(out.Items),offset)...)
 if e!=nil{return e};defer rows.Close()
 for rows.Next(){
  i:=Item{Private:private};var a,b,v,hist,display,assets string
  var derived,prefs,external string
  if e=rows.Scan(&i.ID,&i.Rev,&i.Title,&i.Tags,&i.Note,&prefs,&i.Storage,&display,&assets,&i.Profile.Rating,&i.Profile.State,&i.Profile.Favorite,&hist,&i.HasCover,&i.PictureBytes,&v,&external,&a,&derived,&b);e!=nil{return e}
  if json.Unmarshal([]byte(external),&i.External)!=nil||json.Unmarshal([]byte(prefs),&i.View)!=nil||json.Unmarshal([]byte(derived),&i.Derived)!=nil||json.Unmarshal([]byte(assets),&i.Assets)!=nil||json.Unmarshal([]byte(display),&i.Display)!=nil||json.Unmarshal([]byte(hist),&i.Profile.History)!=nil||json.Unmarshal([]byte(v),&i.Videos)!=nil||json.Unmarshal([]byte(a),&i.Fields)!=nil||json.Unmarshal([]byte(b),&i.Links)!=nil{return invalid}
  out.Items=append(out.Items,i)
 }
 return rows.Err()
}

func recycle(db *sql.DB,i Item,discard bool)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 r,e:=tx.Exec("UPDATE items SET rev=rev+1 WHERE id=? AND rev=?",i.ID,i.Rev)
 if e!=nil{return e};if n,_:=r.RowsAffected();n!=1{return invalid}
 if discard{
  if exists(tx,"SELECT 1 FROM links WHERE item=? AND role='所属收藏'",i.ID){return invalid}
  var refs int
  if e=tx.QueryRow("SELECT count(*) FROM links WHERE target=? AND role<>'所属收藏'",i.ID).Scan(&refs);e!=nil||refs!=0{return invalid}
  _,e=tx.Exec("INSERT INTO trash VALUES(?,datetime('now'))",i.ID)
 }else{r,e=tx.Exec("DELETE FROM trash WHERE item=?",i.ID);if e==nil{if n,_:=r.RowsAffected();n!=1{return invalid}}}
 if e!=nil{return e};return tx.Commit()
}