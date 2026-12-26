package main
import "testing"
func TestInheritedView(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
 must(changeRule(db,"defineProperty",Rule{Path:"图书",Name:"页数",Kind:"数字"}))
 must(save(db,Item{Title:"Book",Tags:"图书/参考",Fields:[]Field{{"页数","数字","88"}}}))
 if saveView(db,"图书",&TagView{Card:[]string{"错误"}})==nil{t.Fatal("unknown field")}
 must(saveView(db,"图书",&TagView{Card:[]string{"页数"},Detail:[]string{"页数"},Columns:[]string{"页数"}}))
 _,e=refactor(db,Change{Kind:"property",From:"页数",To:"总页数",Type:"数字",Apply:true});must(e)
 clone,e:=newLibrary(t.TempDir());must(e);defer clone.public.Close();must(copyLibrary(db,clone.public))
 var o Result;must(collect(clone.public,false,Request{},&o))
 if o.Total!=1||o.Items[0].View==nil||o.Items[0].View.Columns[0]!="总页数"{t.Fatal(o)}
 // Simulate a version 3 snapshot produced before per-tag views existed.
 _,e=db.Exec("DROP TABLE tag_views");must(e);must(copyLibrary(db,clone.public))
 all,e:=views(clone.public);must(e);if len(all)!=0{t.Fatal("stale preferences")}
}
