package main

import (
 "database/sql"
 "strings"
 "math"
 "strconv"
 "time"
)

const catalogDDL=`
CREATE TABLE file_nodes(file INTEGER PRIMARY KEY,kind TEXT,source INTEGER,UNIQUE(kind,source));
CREATE TABLE tag_defs(id INTEGER PRIMARY KEY AUTOINCREMENT,path TEXT UNIQUE NOT NULL,parent INTEGER REFERENCES tag_defs(id));
CREATE TABLE prop_defs(name TEXT PRIMARY KEY,kind TEXT NOT NULL,mode TEXT NOT NULL,choices TEXT NOT NULL);
CREATE TABLE role_defs(name TEXT PRIMARY KEY,inverse TEXT NOT NULL,target_tag TEXT NOT NULL,multiple INTEGER NOT NULL);
CREATE TABLE tag_roles(path TEXT,role TEXT,PRIMARY KEY(path,role));
CREATE TABLE bindings(path TEXT,role TEXT,name TEXT,required INTEGER,initial TEXT,position INTEGER,section TEXT,caption TEXT,
 PRIMARY KEY(path,role,name),CHECK ((path='')<>(role='')));
CREATE TABLE edge_values(edge INTEGER,name TEXT,kind TEXT,value TEXT);
CREATE INDEX edge_lookup ON edge_values(edge);
CREATE TRIGGER clear_edge AFTER DELETE ON links BEGIN DELETE FROM edge_values WHERE edge=old.id; END;
CREATE VIEW active_props AS SELECT m.item,b.* FROM membership m JOIN bindings b ON b.path=m.path AND b.role='';
CREATE VIEW active_roles AS SELECT m.item,r.role FROM membership m JOIN tag_roles r ON r.path=m.path;
`
type Rule struct{
 Path,Role,Name,Kind,Mode,Choices,Initial,Section,Caption,Inverse,TargetTag string
 Required,Multiple,Managed,ReadOnly bool
 Position int
}
type Catalog struct{
 Views map[string]TagView
 Counts map[string]int
 Paths []string
 Props,Relations []Rule
}
func registerPaths(tx *sql.Tx,paths []string)error{
 for _,path:=range paths{
  parent:=""
  for _,part:=range strings.Split(path,"/"){
   p:=part;if parent!=""{p=parent+"/"+part}
   if _,e:=tx.Exec("INSERT INTO tag_defs(path,parent) SELECT ?1,(SELECT id FROM tag_defs WHERE path=?2) WHERE NOT EXISTS(SELECT 1 FROM tag_defs WHERE path=?1)",p,parent);e!=nil{return e}
   parent=p
  }
 }
 return nil
}
func validPath(s string)bool{
 ps,e:=tags(s)
 return e==nil&&len(s)<=512&&len(ps)==1&&ps[0]==s
}
func validValue(kind,choices,v string)bool{
 switch kind{
 case "文本":return true
 case "日期":_,e:=time.Parse("2006-01-02",v);return e==nil
 case "数字":n,e:=strconv.ParseFloat(v,64);return e==nil&&!math.IsNaN(n)&&!math.IsInf(n,0)
 case "布尔":return v=="是"||v=="否"
 case "枚举":for _,x:=range strings.Split(choices,"\n"){if v==x&&x!=""{return true}}
 }
 return false
}
func exists(tx *sql.Tx,q string,args ...any)bool{
 var ok bool
 return tx.QueryRow("SELECT EXISTS("+q+")",args...).Scan(&ok)==nil&&ok
}
func bind(tx *sql.Tx,b Rule)error{
 b.Name=strings.TrimSpace(b.Name)
 if b.Name==""||len(b.Name)>160||len(b.Choices)>8192||(b.Path=="")== (b.Role==""){return invalid}
 if b.Role!=""{
  if !exists(tx,"SELECT 1 FROM role_defs WHERE name=?",b.Role){return invalid}
 }else{
  if !validPath(b.Path){return invalid}
  if e:=registerPaths(tx,[]string{b.Path});e!=nil{return e}
 }
 if b.Mode==""{b.Mode="单值"}
 if b.Mode!="单值"&&b.Mode!="集合"&&b.Mode!="列表"{return invalid}
 switch b.Kind{
 case "文本","日期","数字","布尔":b.Choices=""
 case "枚举":
  seen:=map[string]bool{}
  for _,v:=range strings.Split(b.Choices,"\n"){if v==""||strings.TrimSpace(v)!=v||seen[v]{return invalid};seen[v]=true}
 default:return invalid
 }
 if b.Initial!=""&&!validValue(b.Kind,b.Choices,b.Initial){return invalid}
 if _,e:=tx.Exec("INSERT OR IGNORE INTO prop_defs VALUES(?,?,?,?)",b.Name,b.Kind,b.Mode,b.Choices);e!=nil{return e}
 if !exists(tx,"SELECT 1 FROM prop_defs WHERE name=? AND kind=? AND mode=? AND choices=?",b.Name,b.Kind,b.Mode,b.Choices){return invalid}
 _,e:=tx.Exec("INSERT OR REPLACE INTO bindings VALUES(?,?,?,?,?,?,?,?)",b.Path,b.Role,b.Name,b.Required,b.Initial,b.Position,b.Section,b.Caption)
 return e
}
func bindRole(tx *sql.Tx,r Rule)error{
 if !validPath(r.Path)||strings.TrimSpace(r.Role)==""||len(r.Role)>160{return invalid}
 ps:=[]string{r.Path}
 if r.TargetTag!=""{if !validPath(r.TargetTag){return invalid};ps=append(ps,r.TargetTag)}
 if e:=registerPaths(tx,ps);e!=nil{return e}
 if _,e:=tx.Exec("INSERT OR IGNORE INTO role_defs VALUES(?,?,?,?)",r.Role,r.Inverse,r.TargetTag,r.Multiple);e!=nil{return e}
 if !exists(tx,"SELECT 1 FROM role_defs WHERE name=? AND inverse=? AND target_tag=? AND multiple=?",r.Role,r.Inverse,r.TargetTag,r.Multiple){return invalid}
 _,e:=tx.Exec("INSERT OR IGNORE INTO tag_roles VALUES(?,?)",r.Path,r.Role)
 return e
}
func seedCatalog(tx *sql.Tx)error{
 for i,r:=range managedProps{
  r.Section=r.Path;r.Position=i
  if e:=bind(tx,r);e!=nil{return e}
 }
 if e:=bindRole(tx,Rule{Path:"文件",Role:"所属收藏",Inverse:"文件资源"});e!=nil{return e}
 for _,path:=range []string{"影片","电影","作品/电影"}{
  if e:=bindRole(tx,Rule{Path:path,Role:"演员",Inverse:"出演作品",TargetTag:"人物",Multiple:true});e!=nil{return e}
  if e:=bind(tx,Rule{Path:path,Name:"电影类型",Kind:"文本",Mode:"集合"});e!=nil{return e}
 }
 for _,b:=range []Rule{{Role:"演员",Name:"饰演角色",Kind:"文本"},{Role:"演员",Name:"番位",Kind:"数字"},{Path:"影片",Name:"分类",Kind:"文本",Mode:"集合"},{Path:"人物",Name:"别名",Kind:"文本",Mode:"列表"}}{
  if e:=bind(tx,b);e!=nil{return e}
 }
 return nil
}
func catalog(db *sql.DB)(Catalog,error){
 prefs,err:=views(db);if err!=nil{return Catalog{},err}
 c:=Catalog{prefs,map[string]int{},[]string{},[]Rule{},[]Rule{}}
 rows,e:=db.Query("SELECT path,(SELECT count(*) FROM membership m WHERE m.path=d.path) FROM tag_defs d ORDER BY path");if e!=nil{return c,e}
 for rows.Next(){var s string;var n int;if e=rows.Scan(&s,&n);e!=nil{rows.Close();return c,e};c.Counts[s]=n;c.Paths=append(c.Paths,s)}
 rows.Close();if rows.Err()!=nil{return c,rows.Err()}
 rows,e=db.Query("SELECT b.path,b.role,b.name,p.kind,p.mode,p.choices,b.required,b.initial,b.position,b.section,b.caption FROM bindings b JOIN prop_defs p ON p.name=b.name ORDER BY position,b.name,path")
 if e!=nil{return c,e}
 for rows.Next(){var b Rule;if e=rows.Scan(&b.Path,&b.Role,&b.Name,&b.Kind,&b.Mode,&b.Choices,&b.Required,&b.Initial,&b.Position,&b.Section,&b.Caption);e!=nil{rows.Close();return c,e};b.Managed=managedOwner(b.Name)!="";b.ReadOnly=b.Managed&&(b.Path!=profileTag||b.Name=="观看记录");c.Props=append(c.Props,b)}
 rows.Close();if rows.Err()!=nil{return c,rows.Err()}
 rows,e=db.Query("SELECT t.path,t.role,r.inverse,r.target_tag,r.multiple FROM tag_roles t JOIN role_defs r ON r.name=t.role ORDER BY role,path");if e!=nil{return c,e}
 defer rows.Close()
 for rows.Next(){var r Rule;if e=rows.Scan(&r.Path,&r.Role,&r.Inverse,&r.TargetTag,&r.Multiple);e!=nil{return c,e};c.Relations=append(c.Relations,r)}
 return c,rows.Err()
}
