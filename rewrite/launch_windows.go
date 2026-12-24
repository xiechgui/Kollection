package main

import(
 "database/sql"
 "os/exec"
 "path/filepath"
 "strings"
 "syscall"
 "unsafe"
 "runtime"
)
func targetFile(db *sql.DB,id int64)(string,error){
 var path string;var size,stamp int64
 e:=db.QueryRow("SELECT v.path,v.bytes,v.mtime FROM videos v JOIN roots r ON v.root=r.path WHERE v.rowid=? AND v.missing=0 AND r.offline=0",id).Scan(&path,&size,&stamp)
 if e!=nil||!videoExt[strings.ToLower(filepath.Ext(path))]||!validFile(path,size,stamp){return "",invalid}
 return path,nil
}
func launch(db *sql.DB,id int64,op string)error{
 path,e:=targetFile(db,id);if e!=nil{return e}
 if op=="locate"{
  cmd:=exec.Command("explorer.exe","/select,",path)
  if e=cmd.Start();e!=nil{return e}
  go cmd.Wait()
  return nil
 }
 if op!="play"{return invalid}
 verb,_:=syscall.UTF16PtrFromString("open")
 file,e:=syscall.UTF16PtrFromString(path);if e!=nil{return e}
 shell:=syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
 out,_,_:=shell.Call(0,uintptr(unsafe.Pointer(verb)),uintptr(unsafe.Pointer(file)),0,0,1)
 runtime.KeepAlive(file);runtime.KeepAlive(verb)
 if out<=32{return invalid};return nil
}
