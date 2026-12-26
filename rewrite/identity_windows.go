package main

import (
 "database/sql"
 "net/url"
 "strings"
)

type WebID struct{Site,Kind,Key string}
type WebHit struct{WebID; ID int64; Trashed bool}
const identityDDL=`
CREATE TABLE IF NOT EXISTS web_ids(site TEXT,kind TEXT,code TEXT,item INTEGER,href TEXT,
 PRIMARY KEY(site,kind,code));
CREATE INDEX IF NOT EXISTS web_item ON web_ids(item);
CREATE TRIGGER IF NOT EXISTS remove_web AFTER DELETE ON fields WHEN old.name='来源链接'
 BEGIN DELETE FROM web_ids WHERE item=old.item AND href=old.value; END;
CREATE TRIGGER IF NOT EXISTS remove_item_ids AFTER DELETE ON items
 BEGIN DELETE FROM web_ids WHERE item=old.id; END;`

func webID(raw string)(WebID,error){
 u,e:=url.Parse(raw)
 if e!=nil||u.Hostname()==""||u.User!=nil||(u.Scheme!="https"&&u.Scheme!="http")||len(raw)>8192||strings.ContainsAny(raw," \t\r\n\\"){return WebID{},invalid}
 h:=strings.ToLower(u.Hostname())
 u.Host=strings.ToLower(u.Host)
 if u.Scheme=="https"&&u.Port()=="443"||u.Scheme=="http"&&u.Port()=="80"{u.Host=strings.TrimSuffix(u.Host,":"+u.Port())}
 if u.Path==""{u.Path="/"}
 fallback:=WebID{"url","page",u.String()}
 if u.Host!=h{return fallback,nil}
 domain:=func(s string)bool{return h==s||strings.HasSuffix(h,"."+s)}
 a:=strings.Split(strings.Trim(u.Path,"/"),"/")
 first:=a[0];second:=""
 if len(a)>1{second=a[1]}
 var id WebID
 switch{
 case domain("youtube.com")||h=="youtu.be":
  switch{
  case h=="youtu.be":id=WebID{"youtube","video",first}
  case first=="watch":id=WebID{"youtube","video",u.Query().Get("v")}
  case first=="embed"||first=="shorts"||first=="live":id=WebID{"youtube","video",second}
  case first=="channel"||first=="user"||first=="c":id=WebID{"youtube",first,second}
  case strings.HasPrefix(first,"@"):id=WebID{"youtube","handle",first}
  case first=="playlist":id=WebID{"youtube","playlist",u.Query().Get("list")}
  }
 case domain("bilibili.com"):
  if h=="space.bilibili.com"{id=WebID{"bilibili","user",first}}else if first=="video"{id=WebID{"bilibili","video",second}}
 case domain("pixiv.net"):
  if len(a)>2&&a[0]=="en"{first,second=a[1],a[2]}
  switch first{
  case "artworks":id=WebID{"pixiv","art",second}
  case "users":id=WebID{"pixiv","user",second}
  case "novel":id=WebID{"pixiv","novel",u.Query().Get("id")}
  case "member_illust.php":id=WebID{"pixiv","art",u.Query().Get("illust_id")}
  }
 case h=="www.artstation.com"||h=="artstation.com":
  if first=="artwork"||first=="projects"{id=WebID{"artstation","art",second}}else if len(a)==1&&u.RawQuery==""{id=WebID{"artstation","user",first}}
 }
 if id.Key==""||len(id.Key)>256||strings.ContainsAny(id.Key,"/ \r\n\t"){return fallback,nil}
 return id,nil
}

func addWebID(tx *sql.Tx,item int64,href string,legacy bool)error{
 id,e:=webID(href);if e!=nil{if legacy{return nil};return e}
 if !legacy&&exists(tx,"SELECT 1 FROM web_ids WHERE site=? AND kind=? AND code=? AND item<>?",id.Site,id.Kind,id.Key,item){return invalid}
 _,e=tx.Exec("INSERT OR IGNORE INTO web_ids VALUES(?,?,?,?,?)",id.Site,id.Kind,id.Key,item,href)
 return e
}
func seedWeb(tx *sql.Tx)error{
 rows,e:=tx.Query("SELECT item,value FROM fields WHERE name='来源链接' ORDER BY item");if e!=nil{return e}
 defer rows.Close()
 for rows.Next(){
  var item int64;var href string
  if e=rows.Scan(&item,&href);e!=nil{return e}
  if e=addWebID(tx,item,href,true);e!=nil{return e}
 }
 return rows.Err()
}
func setupWeb(db *sql.DB)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 fresh:=!exists(tx,"SELECT 1 FROM sqlite_master WHERE name='web_ids'")
 if _,e=tx.Exec(identityDDL);e!=nil{return e}
 if fresh{if e=seedWeb(tx);e!=nil{return e}}
 return tx.Commit()
}
func findWeb(db *sql.DB,href string)(WebHit,error){
 var out WebHit
 id,e:=webID(href);if e!=nil{return out,e};out.WebID=id
 e=db.QueryRow("SELECT item,item IN (SELECT item FROM trash) FROM web_ids WHERE site=? AND kind=? AND code=?",id.Site,id.Kind,id.Key).Scan(&out.ID,&out.Trashed)
 if e==sql.ErrNoRows{e=nil}
 return out,e
}
