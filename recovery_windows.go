package main

import (
 "os"
 "path/filepath"
 "strings"
)

func(s *Shelf) loadCatalog()error{
 path:=filepath.Join(s.root,"libraries.json")
 raw,e:=os.ReadFile(path)
 if e!=nil&&!os.IsNotExist(e){return e}
 var labels []bookLabel
 valid:=func(data []byte)bool{
  labels=nil
  if strictJSON(data,&labels)!=nil||len(labels)==0{return false}
  seen:=map[string]bool{}
  for _,x:=range labels{
   if seen[x.ID]||strings.TrimSpace(x.Name)==""{return false}
   if _,err:=s.entry(x);err!=nil{return false}
   seen[x.ID]=true
  }
  return seen["public"]
 }
 good:=e==nil&&valid(raw)
 dirs,err:=os.ReadDir(filepath.Join(s.root,"libraries"))
 if err!=nil&&!os.IsNotExist(err){return err}
 changed:=!good
 if !good{
  backup,err:=os.ReadFile(filepath.Join(s.root,"libraries.recovery.json"))
  if err!=nil&&!os.IsNotExist(err){return err}
  recovered:=err==nil&&valid(backup)
  if !recovered{
   _,existing:=os.Stat(filepath.Join(s.root,"public.db"))
   cautious:=!os.IsNotExist(existing)||e==nil||len(dirs)>0||err==nil
   labels=[]bookLabel{{ID:"public",Name:"普通库",Hidden:cautious,Startup:!cautious}}
   if !cautious{
    b,_:=s.entry(labels[0])
    if _,stat:=os.Stat(b.file);os.IsNotExist(stat){if err=b.create("");err!=nil{return err}}
   }
  }else{for i:=range labels{labels[i].Hidden=true;labels[i].Startup=false}}
  if e==nil{
   if err=os.WriteFile(path+".damaged-"+randomKey(8),raw,0600);err!=nil{return err}
  }
 }
 seen:=map[string]bool{}
 for _,x:=range labels{seen[x.ID]=true}
 discover:=func(id,name string){
  if seen[id]{return}
  b,_:=s.entry(bookLabel{ID:id,Name:name,Hidden:true})
  if st,err:=os.Lstat(b.file);err==nil&&st.Mode().IsRegular(){labels=append(labels,b.bookLabel);changed=true}
 }

 for _,d:=range dirs{
  if d.IsDir()&&d.Type()&os.ModeSymlink==0&&bookID.MatchString(d.Name()){
   discover(d.Name(),"找回的库 "+d.Name()[:10])
  }
 }
 for _,x:=range labels{
  if x.Archived{x.Hidden=true}
  b,_:=s.entry(x)
  b.Encrypted,err=detectEncryption(b.file)
  b.Unavailable=err!=nil
  s.books=append(s.books,b)
 }
 if changed{return s.save()}
 return nil
}
