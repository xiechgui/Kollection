package main

import (
 "database/sql"
 "strconv"
 "strings"
 "time"
)

const profileTag = "个人记录"

var managedProps = []Rule{
 {Path:profileTag,Name:"星标",Kind:"布尔"},
 {Path:profileTag,Name:"个人评分",Kind:"数字"},
 {Path:profileTag,Name:"观看状态",Kind:"枚举",Choices:"待看\n在看\n已看"},
 {Path:profileTag,Name:"观看记录",Kind:"文本",Mode:"列表"},
 {Path:"文件",Name:"文件路径",Kind:"文本"},
 {Path:"文件",Name:"文件大小（字节）",Kind:"数字"},
 {Path:"文件/视频",Name:"视频编码",Kind:"文本"},
 {Path:"文件/视频",Name:"视频宽度",Kind:"数字"},
 {Path:"文件/视频",Name:"视频高度",Kind:"数字"},
 {Path:"文件/视频",Name:"视频时长（秒）",Kind:"数字"},
 {Path:"文件/视频",Name:"视频帧率",Kind:"数字"},
 {Path:"文件/视频",Name:"像素格式",Kind:"文本"},
 {Path:"文件/视频",Name:"视频码率（Mbps）",Kind:"数字"},
}

func managedOwner(name string) string {
 for _,r:=range managedProps{if name==r.Name{return r.Path}}
 return ""
}

// The probe cache remains authoritative. A changed byte count or timestamp
// invalidates the projection immediately, even before the next analysis.
const projectedDDL = `
CREATE VIEW file_properties AS
 SELECT f.file AS item, j.key AS name,
 CASE j.type WHEN 'text' THEN '文本' ELSE '数字' END AS kind,CAST(j.value AS TEXT) AS value
 FROM file_nodes f
 LEFT JOIN videos v ON f.kind='视频' AND v.rowid=f.source
 LEFT JOIN technical t ON t.path=v.path AND t.stamp=v.mtime AND t.bytes=v.bytes
 LEFT JOIN assets a ON f.kind='附件' AND a.id=f.source
 LEFT JOIN pictures p ON f.kind='原图' AND p.item=f.source
 JOIN json_each(json_object(
 '文件路径',coalesce(v.path,nullif(a.path,'')),
 '文件大小（字节）',coalesce(v.bytes,length(a.data),length(p.original)),
 '视频编码',json_extract(t.info,'$.Codec'),
 '视频宽度',json_extract(t.info,'$.Width'),
 '视频高度',json_extract(t.info,'$.Height'),
 '视频时长（秒）',nullif(json_extract(t.info,'$.Seconds'),0),
 '视频帧率',nullif(json_extract(t.info,'$.FPS'),0),
 '像素格式',json_extract(t.info,'$.Pixel'),
 '视频码率（Mbps）',nullif(json_extract(t.info,'$.Mbps'),0)
 )) j
 WHERE j.value IS NOT NULL AND j.value<>'' AND EXISTS(
 SELECT 1 FROM active_props b WHERE b.item=f.file AND b.name=j.key);
CREATE VIEW searchable_fields AS SELECT * FROM fields UNION ALL SELECT * FROM file_properties;
`

func saveProfile(db *sql.DB,r Request)error{
 p:=r.Item.Profile
 if p.Rating<0||p.Rating>5||p.State!=""&&p.State!="待看"&&p.State!="在看"&&p.State!="已看"{return invalid}
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 var raw string
 var rev int64
 if e=tx.QueryRow("SELECT tags,rev FROM items WHERE id=? AND id NOT IN(SELECT item FROM trash)",r.Focus).Scan(&raw,&rev);e!=nil{return e}
 if r.Item.Rev!=0&&r.Item.Rev!=rev{return invalid}
 if !exists(tx,"SELECT 1 FROM membership WHERE item=? AND path=?",r.Focus,profileTag){
  if len(strings.Fields(raw))>=100{return invalid}
  raw=strings.TrimSpace(raw+" "+profileTag)
  if e=indexTags(tx,r.Focus,[]string{profileTag});e!=nil{return e}
 }
 if _,e=tx.Exec("UPDATE items SET tags=?,rev=rev+1 WHERE id=?",raw,r.Focus);e!=nil{return e}
 if _,e=tx.Exec("DELETE FROM fields WHERE item=? AND name IN ('星标','个人评分','观看状态')",r.Focus);e!=nil{return e}
 if r.Kind=="watch"{
  p.State="已看"
  if _,e=tx.Exec("INSERT INTO fields VALUES(?,'观看记录','文本',?)",r.Focus,time.Now().Format(time.RFC3339Nano));e!=nil{return e}
 }
 fav:="否";if p.Favorite{fav="是"}
 values:=[]Field{{"星标","布尔",fav}}
 if p.Rating>0{values=append(values,Field{"个人评分","数字",strconv.Itoa(p.Rating)})}
 if p.State!=""{values=append(values,Field{"观看状态","枚举",p.State})}
 if e=writeValues(tx,r.Focus,[]string{profileTag},grants{},0,"",values);e!=nil{return e}
 return tx.Commit()
}
