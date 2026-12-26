package catalog

import "database/sql"

// An optional one-time example. No persistent dependency on a template.
func starter(tx *sql.Tx,s *State) error {
    if len(s.Tags)!=0{return Conflict}
    for _,name:=range []string{"作品","人物","笔记"} {
        if err:=s.tag(tx,Tag{Name:name});err!=nil{return err}
    }
    next,err:=snapshot(tx)
    if err!=nil{return err}
    work,person,note:=next.Tags[0].ID,next.Tags[1].ID,next.Tags[2].ID
    if err=next.tag(tx,Tag{Name:"图书",Parent:work});err!=nil{return err}
    next,err=snapshot(tx)
    if err!=nil{return err}
    for _,p:=range []Property{
        {Owner:work,Name:"发布日期",Kind:"date",Mode:"single"},
        {Owner:work,Name:"作者",Kind:"reference",Mode:"list",Target:person,Reverse:"创作的作品",Extras:[]string{"署名","分工"}},
        {Owner:next.Tags[3].ID,Name:"出版社",Kind:"text",Mode:"single"},
        {Owner:person,Name:"别名",Kind:"text",Mode:"set"},
        {Owner:note,Name:"正文",Kind:"long",Mode:"single"},
        {Owner:note,Name:"相关收藏",Kind:"reference",Mode:"set",Reverse:"相关笔记"},
    }{
        if err=next.property(tx,p);err!=nil{return err}
    }
    return nil
}
