package main

import (
    "database/sql"
    "errors"
    "encoding/json"
    "path/filepath"
    "testing"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

type command struct{
    Op,ID string
    Revision int64
    Item c.Item
    Tag c.Tag
    Property c.Property
}
func applyTest(db *sql.DB,in command)(*c.State,error){
    if in.Op!="read"{
        op:=c.Operation{ID:in.ID}
        switch in.Op{
        case "tag":
            op.Op="tag.create";op.Tag=&in.Tag
            if in.Tag.ID!=""{op=c.Operation{ID:in.Tag.ID,Op:"tag.rename"};op.Name=&in.Tag.Name}
        case "property":op.Op="property.create";op.Property=&in.Property
        case "save":
            op.Op="item.create"
            if in.Item.ID!=""{op.Op="item.update";op.ID=in.Item.ID}
            op.Name=&in.Item.Name;op.Tags=in.Item.Tags;op.Values=in.Item.Values;op.Revision=in.Item.Revision
            if op.Tags==nil{op.Tags=[]string{}}
        case "deleteTag":op.Op="tag.delete"
        case "deleteProperty":op.Op="property.delete"
        case "deleteItem":
            op.Op="item.delete"
            d,e:=c.Get(db,in.ID)
            if e!=nil{return nil,e}
            op.Revision=d.Revision
        }
        _,e:=c.Execute(db,c.Batch{Atomic:true,Revision:&in.Revision,Operations:[]c.Operation{op}})
        if e!=nil{return nil,e}
    }
    s,e:=c.Describe(db)
    if e!=nil{return nil,e}
    page,e:=c.QueryItems(db,c.Query{})
    if e!=nil{return nil,e}
    b,e:=json.Marshal(page.Items)
    if e!=nil{return nil,e}
    return s.State,json.Unmarshal(b,&s.Items)
}
type fixture struct{
    t *testing.T
    db *sql.DB
    *c.State
}
func start(t *testing.T)*fixture{
    db,e:=open(filepath.Join(t.TempDir(),"sample.db"),"")
    if e!=nil{t.Fatal(e)}
    t.Cleanup(func(){db.Close()})
    if e=schema(db);e!=nil{t.Fatal(e)}
    f:=&fixture{t,db,&c.State{}}
    f.do(command{Op:"read"})
    return f
}
func(f *fixture) do(cmd command){
    f.t.Helper()
    cmd.Revision=f.Revision
    next,e:=applyTest(f.db,cmd)
    if e!=nil{f.t.Fatal(cmd.Op,e)}
    f.State=next
}
func(f *fixture) fail(cmd command,want error){
    f.t.Helper()
    cmd.Revision=f.Revision
    before,_:=json.Marshal(f.State)
    if _,e:=applyTest(f.db,cmd);!errors.Is(e,want){f.t.Fatalf("got %v want %v",e,want)}
    f.do(command{Op:"read"})
    after,_:=json.Marshal(f.State)
    if string(before)!=string(after){f.t.Fatal("partial write")}
}
func(f *fixture) tag(name,parent string)string{
    f.do(command{Op:"tag",Tag:c.Tag{Name:name,Parent:parent}})
    return f.Tags[len(f.Tags)-1].ID
}
func(f *fixture) prop(p c.Property)string{
    f.do(command{Op:"property",Property:p})
    return f.Properties[len(f.Properties)-1].ID
}
func(f *fixture) save(name string,tags []string,v map[string][]c.Value)string{
    f.t.Helper()
    // Updated timestamps can tie on Windows. Resolve the new ID independently of sort order.
    known:=map[string]bool{}
    for _,item:=range f.Items{known[item.ID]=true}
    f.do(command{Op:"save",Item:c.Item{Name:name,Tags:tags,Values:v}})
    for _,item:=range f.Items{if !known[item.ID]{return item.ID}}
    f.t.Fatal("new item missing")
    return ""
}
func TestBlankAndName(t *testing.T){
    f:=start(t)
    if len(f.Tags)+len(f.Properties)+len(f.Items)!=0{t.Fatal("seeded automatically")}
    f.save("  海风  ",nil,nil)
    if f.Items[0].Name!="海风"{t.Fatal("name")}
    if strictJSON([]byte(`{"op":"save","item":{"title":"old"}}`),new(command))==nil{t.Fatal("old key accepted")}
}
func TestIndependentOwnership(t *testing.T){
    f:=start(t)
    a,b:=f.tag("作品",""),f.tag("笔记","")
    x:=f.prop(c.Property{Owner:a,Name:"评分",Kind:"integer",Mode:"single"})
    y:=f.prop(c.Property{Owner:b,Name:"评分",Kind:"enum",Mode:"set",Options:[]string{"好","差"}})
    v:=map[string][]c.Value{x:{{Text:"10"}},y:{{Text:"好"}}}
    f.fail(command{Op:"save",Item:c.Item{Name:"A",Tags:[]string{b},Values:v}},c.Invalid)
    f.save("A",[]string{b,a},v)
    f.do(command{Op:"tag",Tag:c.Tag{ID:a,Name:"其他"}})
    f.do(command{Op:"deleteTag",ID:a})
    if len(f.Items[0].Values)!=1||f.Items[0].Values[y][0].Text!="好"{t.Fatal("cross-tag loss")}
}
func TestBranchRemoval(t *testing.T){
    f:=start(t)
    a:=f.tag("作品","")
    b,d:=f.tag("图书",a),f.tag("游戏",a)
    p:=f.prop(c.Property{Owner:a,Name:"说明",Kind:"text",Mode:"single"})
    f.save("A",[]string{b,d},map[string][]c.Value{p:{{Text:"keep"}}})
    f.fail(command{Op:"deleteTag",ID:a},c.InUse)
    f.do(command{Op:"deleteTag",ID:b})
    if len(f.Items[0].Values)!=1{t.Fatal("lost inherited value")}
    f.do(command{Op:"deleteTag",ID:d})
    if len(f.Items[0].Values)!=0{t.Fatal("orphan value")}
}
func TestReferenceConstraints(t *testing.T){
    f:=start(t)
    author:=f.tag("人物","")
    writer:=f.tag("作家",author)
    work:=f.tag("作品","")
    p:=f.prop(c.Property{Owner:work,Name:"作者",Kind:"reference",Mode:"list",Target:author,Extras:[]string{"角色"}})
    id:=f.save("A",[]string{writer},nil)
    target:=*f.Items[0]
    target.Tags=nil
    book:=f.save("B",[]string{work},map[string][]c.Value{p:{{Target:id,Extras:[]string{"一"}},{Target:id,Extras:[]string{"二"}}}})
    detail,e:=c.Get(f.db,book)
    if e!=nil{t.Fatal(e)}
    links:=detail.Values[p]
    if len(links)!=2||len(links[0].Extras)!=1||len(links[1].Extras)!=1||
        links[0].Extras[0]!="一"||links[1].Extras[0]!="二"{t.Fatalf("reference order: %+v",links)}
    f.fail(command{Op:"save",Item:target},c.InUse)
    f.fail(command{Op:"deleteTag",ID:writer},c.InUse)
    f.fail(command{Op:"deleteItem",ID:id},c.InUse)
    f.fail(command{Op:"save",Item:c.Item{Name:"bad",Tags:[]string{work},Values:map[string][]c.Value{p:{{Target:"unknown"}}}}},c.Invalid)
    f.do(command{Op:"deleteProperty",ID:p})
    f.do(command{Op:"deleteItem",ID:id})
}
func TestValueRules(t *testing.T){
    f:=start(t)
    a:=f.tag("A","")
    for _,pair:=range [][2]string{{"integer","0.5"},{"decimal","NaN"},{"date","2026-02-29"},{"url","file:///test"},{"boolean","0"}}{
        p:=f.prop(c.Property{Owner:a,Name:pair[0],Kind:pair[0],Mode:"single"})
        f.fail(command{Op:"save",Item:c.Item{Name:"invalid",Tags:[]string{a},Values:map[string][]c.Value{p:{{Text:pair[1]}}}}},c.Invalid)
    }
    p:=f.prop(c.Property{Owner:a,Name:"评分",Kind:"decimal",Mode:"set"})
    f.fail(command{Op:"save",Item:c.Item{Name:"invalid",Tags:[]string{a},Values:map[string][]c.Value{p:{{Text:"1"},{Text:"1.0"}}}}},c.Duplicate)
}
func TestConflict(t *testing.T){
    f:=start(t)
    f.save("A",nil,nil)
    if _,e:=applyTest(f.db,command{Op:"save",Item:c.Item{Name:"B"}});e!=c.Conflict{t.Fatal(e)}
    stale:=*f.Items[0]
    f.do(command{Op:"save",Item:stale})
    f.fail(command{Op:"save",Item:stale},c.Conflict)
}
