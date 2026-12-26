package main

import (
 "testing"
 "database/sql"
)

func TestDefinitionsAndEdges(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
 def:=Rule{Path:"作品",Name:"题材",Mode:"集合",Kind:"枚举",Choices:"科幻\n喜剧"}
 must(changeRule(db,"defineProperty",def))
 def.Path="共享";must(changeRule(db,"defineProperty",def))
 must(changeRule(db,"defineProperty",Rule{Path:"作品",Name:"排序",Kind:"数字",Initial:"1",Required:true}))
 must(changeRule(db,"defineProperty",Rule{Path:"共享",Name:"顺序",Kind:"文本",Mode:"列表"}))
 must(save(db,Item{Title:"甲",Tags:"人物/演员"}))
 if save(db,Item{Title:"Orphan",Fields:[]Field{{"无标签","文本","x"}}})==nil{t.Fatal("orphan")}
 f:=Field{"题材","枚举","科幻"}
 i:=Item{Title:"电影 A",Tags:"作品/电影 共享",Fields:[]Field{f,f},Links:[]Link{
  {Role:"演员",Target:1,Fields:[]Field{{"饰演角色","文本","哥哥"}}},
  {Role:"演员",Target:1,Fields:[]Field{{"饰演角色","文本","弟弟"}}},
 }}
 if save(db,i)==nil{t.Fatal("duplicate in set")}
 i.Fields[1].Value="无效";if save(db,i)==nil{t.Fatal("enum")}
 i.Fields[1].Value="喜剧"
 i.Fields=append(i.Fields,Field{"顺序","文本","a"},Field{"顺序","文本","a"})
 must(save(db,i))
 get:=func(db *sql.DB,r Request)Item{
  t.Helper();var o Result;must(collect(db,false,r,&o));if o.Total!=1{t.Fatal(o.Total)};return o.Items[0]
 }
 i=get(db,Request{Criteria:Criteria{Exact:true,FieldName:"题材",FieldValue:"喜剧",Role:"演员",EdgeName:"饰演角色",EdgeValue:"弟弟"}})
 if len(i.Fields)!=5||len(i.Links)!=2||i.Links[0].ID==i.Links[1].ID||i.Links[0].Fields[0].Value!="哥哥"{t.Fatal(i)}
 id:=i.Links[1].ID
 i.Links=i.Links[1:];must(save(db,i))
 copy,e:=newLibrary(t.TempDir());must(e);defer copy.public.Close();must(copyLibrary(db,copy.public))
 i=get(copy.public,Request{Focus:i.ID});if i.Links[0].ID!=id||i.Links[0].Fields[0].Value!="弟弟"{t.Fatal(i)}
 i.Tags="共享";must(save(db,i))
 i=get(db,Request{Focus:i.ID});if len(i.Fields)!=4||len(i.Links)!=0{t.Fatal("cascade",i)}
 must(batch(db,Request{Selected:[]Selection{{i.ID,i.Rev}},RemoveTags:"共享"}))
 i=get(db,Request{Focus:i.ID});if len(i.Fields)!=0{t.Fatal("batch prune")}
 var n int;must(db.QueryRow("SELECT count(*) FROM edge_values").Scan(&n));if n!=0{t.Fatal("dangling edge values")}
 must(changeRule(db,"dropTag",Rule{Path:"共享"}))
 must(save(db,Item{Title:"temporary",Tags:"样例/删除",Fields:[]Field{{"测试专属","文本","test-only"}}}))
 must(changeRule(db,"dropTag",Rule{Path:"样例/删除"}))
 must(db.QueryRow("SELECT count(*) FROM fields WHERE name='测试专属'").Scan(&n));if n!=0{t.Fatal("tag definition cascade")}
 must(db.QueryRow("SELECT count(*) FROM items WHERE title='temporary' AND tags=''").Scan(&n));if n!=1{t.Fatal("item should survive definition removal")}
 if changeRule(db,"dropTag",Rule{Path:"人物"})==nil{t.Fatal("parent deletion")}
}
