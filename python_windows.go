package main
import("bytes";"context";"encoding/json";"os";"os/exec";"path/filepath";"strings";"syscall";"time")
type bounded struct{data bytes.Buffer}
func(b *bounded)Write(p []byte)(int,error){if b.data.Len()+len(p)>524288{return 0,invalid};return b.data.Write(p)}
func pythonSource(name,code string)([]byte,error){
 dir,tool:=os.Getenv("KOLLECTION_PY_DIR"),os.Getenv("KOLLECTION_PYTHON")
 id:=strings.TrimPrefix(name,"py:")
 if !filepath.IsAbs(dir)||!filepath.IsAbs(tool)||!providerID.MatchString(id)||!validCode.MatchString(code){return nil,invalid}
 script:=filepath.Join(dir,id+".py")
 if skip,e:=reparse(script);e!=nil||skip{return nil,invalid}
 ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
 cmd:=exec.CommandContext(ctx,tool,"-I","-B","-X","utf8",script)
 cmd.Dir=dir;cmd.Env=[]string{"SystemRoot="+os.Getenv("SystemRoot"),"TEMP="+os.TempDir(),"TMP="+os.TempDir()}
 cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
 data,_:=json.Marshal(map[string]string{"code":code})
 cmd.Stdin=bytes.NewReader(data)
 var buf bounded;cmd.Stdout=&buf;cmd.WaitDelay=time.Second
 if e:=cmd.Run();e!=nil||!json.Valid(buf.data.Bytes()){return nil,invalid}
 return buf.data.Bytes(),nil
}
