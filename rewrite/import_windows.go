package main

import (
 "context"
 "database/sql"
 "io/fs"
 "net/url"
 "os"
 "path/filepath"
 "strings"
)

type LocalReference struct{Path string;Bytes int64}
type FolderPreview struct{Files []LocalReference;Skipped int;Truncated bool}

// This route only enumerates regular files under a user-specified Windows
// directory. It never sends local contents, follows junctions or starts tools.
func listReferences(ctx context.Context,raw string)(FolderPreview,error){
 p:=FolderPreview{Files:[]LocalReference{}}
 root,e:=cleanRoot(raw);if e!=nil{return p,e}
 for d:=root;len(d)>3;d=filepath.Dir(d){
  skip,err:=reparse(d);if err!=nil||skip{return p,invalid}
 }
 st,e:=os.Stat(root);if e!=nil||!st.IsDir(){return p,invalid}
 e=filepath.WalkDir(root,func(path string,d fs.DirEntry,err error)error{
  if ctx.Err()!=nil{return ctx.Err()}
  if err!=nil{if path==root{return err};p.Skipped++;return nil}
  skip,err:=reparse(path)
  if skip||err!=nil||d.Type()&os.ModeSymlink!=0{
   p.Skipped++;if d.IsDir(){return filepath.SkipDir};return nil
  }
  if d.IsDir(){return nil}
  info,e:=d.Info()
  if e!=nil||!info.Mode().IsRegular()||len(path)>4096{p.Skipped++;return nil}
  if len(p.Files)>=5000{p.Truncated=true;return filepath.SkipAll}
  p.Files=append(p.Files,LocalReference{path,info.Size()})
  return nil
 })
 return p,e
}

// l.api serializes imports with other local writes. Each accepted entry uses
// the same atomic write, tag validation and file linkage as the editor.
func importOne(db *sql.DB,r Request)(bool,error){
 i:=r.Item
 if i.ID!=0||len(r.Files)>1||len(i.Links)>0||i.Tags==""{return false,invalid}
 var duplicate bool
 var e error
 if len(r.Files)==0{
  href:=""
  for _,f:=range i.Fields{if f.Name=="来源链接"{href=f.Value}}
  u,err:=url.Parse(href)
  if err!=nil||u.Hostname()==""||u.User!=nil||(u.Scheme!="http"&&u.Scheme!="https"){return false,invalid}
  e=db.QueryRow("SELECT EXISTS(SELECT 1 FROM fields WHERE name='来源链接' AND value=?)",href).Scan(&duplicate)
 }else{
  f:=&r.Files[0];if f.ID!=0{return false,invalid}
  if f.Path!=""{
   f.Path=filepath.Clean(f.Path)
   e=db.QueryRow(`SELECT EXISTS(SELECT 1 FROM assets WHERE path=?1 COLLATE NOCASE UNION ALL SELECT 1 FROM videos WHERE path=?1 COLLATE NOCASE)`,f.Path).Scan(&duplicate)
  }else{
   e=db.QueryRow("SELECT EXISTS(SELECT 1 FROM assets WHERE name=? AND length(data)=? AND data=?)",f.Name,len(f.Data),f.Data).Scan(&duplicate)
  }
 }
 if e!=nil||duplicate{return duplicate,e}
 return false,saveBundle(db,i,nil,r.Files)
}
