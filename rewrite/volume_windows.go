package main
import("database/sql";"strings";"syscall";"unsafe";"os")
var volproc=syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeNameForVolumeMountPointW")
func volume(path string)string{
 if len(path)<3||path[1]!=':'{return ""}
 root,e:=syscall.UTF16PtrFromString(path[:3]);if e!=nil{return ""}
 var buf [128]uint16
 ok,_,_:=volproc.Call(uintptr(unsafe.Pointer(root)),uintptr(unsafe.Pointer(&buf[0])),128)
 if ok==0{return ""}
 return strings.ToLower(syscall.UTF16ToString(buf[:]))
}
func bindRoot(tx *sql.Tx,path string)error{
 v:=volume(path)
 var known string
 e:=tx.QueryRow("SELECT guid FROM volumes WHERE root=? COLLATE NOCASE",path).Scan(&known)
 if e==nil{if v!=known{return invalid};return nil}
 if e!=sql.ErrNoRows{return e}
 if v==""{return nil}
 _,e=tx.Exec("INSERT INTO volumes VALUES(?,?)",path,v)
 return e
}
func relocate(db *sql.DB,old,next string)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 if len(old)<=3||len(next)<=3{return invalid}
 var n int
 if e=tx.QueryRow("SELECT count(*) FROM roots WHERE path<>? AND (instr(lower(path||char(92)),lower(?||char(92)))=1 OR instr(lower(?||char(92)),lower(path||char(92)))=1)",old,next,next).Scan(&n);e!=nil||n!=0{return invalid}
 for _,q:=range []string{
  "UPDATE technical SET path=?2||substr(path,length(?1)+1) WHERE path IN (SELECT path FROM videos WHERE root=?1)",
  "UPDATE videos SET root=?2,path=?2||substr(path,length(?1)+1) WHERE root=?1",
  "UPDATE roots SET path=?2,offline=0 WHERE path=?1",
  "UPDATE volumes SET root=?2 WHERE root=?1",
  "UPDATE jobs SET root=?2 WHERE root=?1",
 }{if _,e=tx.Exec(q,old,next);e!=nil{return e}}
 return tx.Commit()
}
func reconnect(db *sql.DB){
 rows,e:=db.Query("SELECT root,guid FROM volumes");if e!=nil{return}
 data:=map[string]string{}
 for rows.Next(){var path,v string;if rows.Scan(&path,&v)==nil&&len(path)>3{data[path]=v}}
 rows.Close()
 if len(data)==0{return}
 drives:=map[string]string{}
 mask,_,_:=syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives").Call()
 for d:=0;d<26;d++{if mask&(1<<d)==0{continue};root:=string(rune('A'+d))+":\\";if v:=volume(root);v!=""{drives[v]=root}}
 for path,v:=range data{
  dir:=drives[v]
  if volume(path)==v{dir=path[:3]}
  next:=dir+path[3:]
  if dir!=""{if st,e:=os.Stat(next);e==nil&&st.IsDir(){if next==path||relocate(db,path,next)==nil{db.Exec("UPDATE roots SET offline=0 WHERE path=?",next);continue}}}
  db.Exec("UPDATE roots SET offline=1 WHERE path=?",path)
 }
}
