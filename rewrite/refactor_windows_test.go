package main
import "testing"

func TestSubtreeMove(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
 must(save(db,Item{Title:"old",Tags:"资料/原画/草稿",Fields:[]Field{{"作者名","文本","A"}}}))
 must(save(db,Item{Title:"new",Tags:"图集",Fields:[]Field{{"画布","文本","B"}}}))
 must(changeRule(db,"defineRole",Rule{Path:"图集",Role:"参考",TargetTag:"资料/原画/草稿"}))
 _,e=db.Exec(`INSERT INTO smart VALUES('s','{"Tag":"资料/原画/草稿"}')`);must(e)
 c:=Change{Kind:"move",From:"资料/原画",To:"绘画/习作"}
 x,e:=refactor(db,c);must(e)
 if x.Tags!=2||x.Items!=1||x.Filters!=1{t.Fatal(x)}
 var s string
 get:=func()string{must(db.QueryRow("SELECT tags FROM items WHERE id=1").Scan(&s));return s}
 if get()!="资料/原画/草稿"{t.Fatal("preview")}
 c.Apply=true;_,e=refactor(db,c);must(e)
 if get()!="绘画/习作/草稿"{t.Fatal(s)}
 if _,e=refactor(db,Change{Kind:"move",From:"绘画",To:"绘画/子级",Apply:true});e==nil{t.Fatal("cycle")}
 _,e=refactor(db,Change{Kind:"merge",From:"绘画/习作",To:"图集",Apply:true});must(e)
 var out Result;must(collect(db,false,Request{Tag:"图集"},&out))
 if out.Total!=2||get()!="图集/草稿"{t.Fatal(out)}
 must(db.QueryRow("SELECT target_tag FROM role_defs WHERE name='参考'").Scan(&s));if s!="图集/草稿"{t.Fatal(s)}
 must(db.QueryRow("SELECT json_extract(rule,'$.Tag') FROM smart WHERE name='s'").Scan(&s));if s!="图集/草稿"{t.Fatal(s)}
}
