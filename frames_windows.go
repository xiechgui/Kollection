package main
import("context";"os";"os/exec";"path/filepath";"syscall";"strconv";"time")
func(l *Library) frame(t string,r Request)([]byte,error){
 db:=l.sessions[t].db
 var data []byte
 if r.Kind!="capture"{
  var item int64
  e:=db.QueryRow("SELECT f.pic,v.item FROM frames f JOIN videos v ON v.rowid=f.video AND f.bytes=v.bytes AND f.stamp=v.mtime WHERE f.video=?",r.VideoID).Scan(&data,&item)
  if e==nil&&r.Kind=="poster"{_,e=db.Exec("INSERT OR REPLACE INTO artwork VALUES(?,?)",item,data)}
  return data,e
 }
 if l.cancel!=nil||r.Offset<0||r.Offset>604800{return nil,invalid}
 path,e:=targetFile(db,r.VideoID);if e!=nil{return nil,e}
 var size,stamp int64
 if e=db.QueryRow("SELECT bytes,mtime FROM videos WHERE rowid=?",r.VideoID).Scan(&size,&stamp);e!=nil{return nil,e}
 exe,e:=os.Executable();if e!=nil{return nil,e};tool:=filepath.Join(filepath.Dir(exe),"ffmpeg.exe")
 if skip,e:=reparse(tool);skip||e!=nil{return nil,invalid}
 ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
 l.Unlock()
 cmd:=exec.CommandContext(ctx,tool,"-nostdin","-v","error","-protocol_whitelist","file,pipe","-ss",strconv.Itoa(r.Offset),"-threads","2","-i",path,"-map","0:V:0","-frames:v","1","-vf","scale=720:480:force_original_aspect_ratio=decrease","-c:v","mjpeg","-threads","1","-f","image2pipe","pipe:1")
 cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true};cmd.Dir=filepath.Dir(tool);cmd.Env=[]string{"SystemRoot="+os.Getenv("SystemRoot")}
 data,e=cmd.Output();cancel()
 l.Lock()
 if s,ok:=l.sessions[t];!ok||!time.Now().Before(s.until)||e!=nil||len(data)==0||len(data)>4<<20||!validFile(path,size,stamp){return nil,invalid}
 _,e=db.Exec("INSERT OR REPLACE INTO frames VALUES(?,?,?,?,?)",r.VideoID,stamp,size,r.Offset,data)
 return data,e
}