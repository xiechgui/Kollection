package main
import "testing"

func TestNestedQuery(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
 must(save(db,Item{Title:"Ana",Tags:"人物/演员",Fields:[]Field{{"出生年","数字","1995"}}}))
 must(save(db,Item{Title:"Ben",Tags:"人物/演员",Fields:[]Field{{"出生年","数字","1985"}}}))
 must(save(db,Item{Title:"Demo",Tags:"电影",Links:[]Link{
  {Role:"演员",Target:1,Fields:[]Field{{"番位","数字","2"}}},
  {Role:"演员",Target:2,Fields:[]Field{{"番位","数字","1"}}},
 }}))
 root:=Condition{Kind:"group",Mode:"all",Children:[]Condition{
  {Kind:"group",Mode:"any",Children:[]Condition{{Kind:"tag",Tag:"电影"},{Kind:"tag",Tag:"动画"}}},
  {Kind:"title",Not:true,Value:"omit"},
  {Kind:"link",Role:"演员",Mode:"all",Children:[]Condition{{Kind:"field",Property:"出生年",Mode:"range",Value:"1990",Upper:"2000"},{Kind:"edge",Property:"番位",Mode:"eq",Value:"1"}}},
 }}
 count:=func(want int){
  t.Helper();var out Result;must(collect(db,false,Request{Criteria:Criteria{Tree:&root}},&out))
  if out.Total!=want{t.Fatal(want,out.Total)}
 }
 count(0);root.Children[2].Children[1].Value="2";count(1)
 root=Condition{Kind:"link",Reverse:true,Role:"演员",Mode:"all",Children:[]Condition{{Kind:"title",Value:"Demo"}}}
 count(2);root.Children[0].Value="' OR 1=1 --";count(0)
 root=Condition{Kind:"field",Mode:"range",Property:"出生年",Value:"4",Upper:"2"}
 if _,e=(&queryPlan{}).build(root,"i","",0);e==nil{t.Fatal("inverted range")}
}
