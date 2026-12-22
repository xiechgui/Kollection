package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "math"
 "os"
 "os/exec"
 "path/filepath"
 "strconv"
 "strings"
 "syscall"
 "time"
)

type StreamInfo struct{
 Width, Height int
 Codec, Pixel string
 FPS, Seconds, Mbps float64
}
type ProbeReply struct{
 Cursor int64
 Status string
 Info *StreamInfo
}
func positive(raw string)float64{
 n,e:=strconv.ParseFloat(raw,64)
 if e!=nil||n<=0||math.IsInf(n,0)||math.IsNaN(n){return 0}
 return n
}
func rate(raw string)float64{
 a,b,ok:=strings.Cut(raw,"/")
 if !ok{return positive(a)}
 if d:=positive(b);d>0{return positive(a)/d}
 return 0
}
func streamInfo(data []byte)(*StreamInfo,error){
 var report struct{
  Streams []struct{
   Width,Height int
   Codec string `json:"codec_name"`
   Pixel string `json:"pix_fmt"`
   Average string `json:"avg_frame_rate"`
   Nominal string `json:"r_frame_rate"`
   Duration string
  }
  Format struct{ Duration string; Bitrate string `json:"bit_rate"` }
 }
 if json.Unmarshal(data,&report)!=nil||len(report.Streams)==0{return nil,invalid}
 v:=report.Streams[0]
 if v.Width<=0||v.Height<=0||v.Codec==""{return nil,invalid}
 info:=&StreamInfo{v.Width,v.Height,v.Codec,v.Pixel,rate(v.Average),positive(report.Format.Duration),positive(report.Format.Bitrate)/1e6}
 if info.Seconds==0{info.Seconds=positive(v.Duration)}
 if info.FPS==0{info.FPS=rate(v.Nominal)}
 return info,nil
}
func helper()string{
 exe,e:=os.Executable();if e!=nil{return ""}
 p:=filepath.Join(filepath.Dir(exe),"ffprobe.exe")
 if ok,e:=reparse(p);ok||e!=nil{return ""}
 return p
}
func validFile(path string,size,stamp int64)bool{
 for d:=path;len(d)>3;d=filepath.Dir(d){
  if skip,e:=reparse(d);e!=nil||skip{return false}
  if filepath.Dir(d)==d{return false}
 }
 st,e:=os.Stat(path)
 return e==nil&&st.Mode().IsRegular()&&st.Size()==size&&st.ModTime().UnixNano()==stamp
}
func probeFile(ctx context.Context,tool,path string,size,stamp int64)(*StreamInfo,error){
 if !validFile(path,size,stamp){return nil,invalid}
 cmd:=exec.CommandContext(ctx,tool,"-v","error","-protocol_whitelist","file","-select_streams","V:0","-show_entries","stream=width,height,codec_name,pix_fmt,avg_frame_rate,r_frame_rate,duration:format=duration,bit_rate","-of","json","-i",path)
 cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
 cmd.Dir=filepath.Dir(tool)
 cmd.Env=[]string{"SystemRoot="+os.Getenv("SystemRoot")}
 data,e:=cmd.Output()
 if e!=nil||!validFile(path,size,stamp){return nil,invalid}
 return streamInfo(data)
}
// Called with Library locked. Never accept a client-provided arbitrary file path.
func(l *Library) analyze(token string,r Request)(ProbeReply,error){
 s,ok:=l.sessions[token]
 if !ok||r.Cursor<0||r.VideoID<0||r.VideoID==0&&r.Root==""{return ProbeReply{},invalid}
 if l.cancel!=nil{return ProbeReply{Status:"busy"},nil}
 tool:=helper();if tool==""{return ProbeReply{Status:"tool"},nil}
 var id,size,stamp int64
 var path string
 err:=s.db.QueryRow(`SELECT v.rowid,v.path,v.bytes,v.mtime FROM videos v JOIN roots r ON r.path=v.root
 WHERE v.missing=0 AND r.offline=0 AND ((?1>0 AND v.rowid=?1) OR
 (?1=0 AND v.root=?2 AND v.rowid>?3 AND NOT EXISTS(SELECT 1 FROM technical t WHERE t.path=v.path AND t.bytes=v.bytes AND t.stamp=v.mtime)))
 ORDER BY v.rowid LIMIT 1`,r.VideoID,r.Root,r.Cursor).Scan(&id,&path,&size,&stamp)
 if err==sql.ErrNoRows{return ProbeReply{Status:"done"},nil}
 if err!=nil{return ProbeReply{},err}
 ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second)
 l.cancel=cancel;l.owner=token
 defer func(){cancel();l.cancel=nil;l.owner=""}()
 l.Unlock()
 info,e:=probeFile(ctx,tool,path,size,stamp)
 l.Lock()
 if session,ok:=l.sessions[token];!ok||!session.until.After(time.Now()){return ProbeReply{},invalid}
 if e!=nil{return ProbeReply{Cursor:id,Status:"failed"},nil}
 data,e:=json.Marshal(info);if e!=nil{return ProbeReply{},e}
 _,e=s.db.Exec("INSERT OR REPLACE INTO technical(path,bytes,stamp,info) VALUES(?,?,?,?)",path,size,stamp,string(data))
 return ProbeReply{Cursor:id,Status:"ok",Info:info},e
}
