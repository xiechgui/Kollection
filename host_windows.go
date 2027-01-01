package main

import (
    "bytes"
    _ "embed"
    "encoding/json"
    "os"
    "os/exec"
    "path/filepath"
    "strings"
    "syscall"
    "time"
    "unsafe"

    "golang.org/x/sys/windows"
)

//go:embed sdk/kollection.py
var sdk string

type instance struct{pending json.RawMessage; redact []string; key string; mapping mapping; task *task; approved bool}

func pythonPath()string{
    if path:=os.Getenv("KOLLECTION_PYTHON");path!=""{
        if !filepath.IsAbs(path){return ""}
        if f,e:=os.Stat(path);e==nil&&f.Mode().IsRegular(){return path}
        return ""
    }
    p,e:=exec.LookPath("python.exe")
    if e!=nil||!filepath.IsAbs(p)||strings.Contains(strings.ToLower(p),`\microsoft\windowsapps\`){return ""}
    return p
}

// Only the fixed loader is on the process command line. The approved bytes and
// ephemeral grant enter through a private pipe after job assignment.
const loader=`import sys,json,traceback
def run():
    h=json.loads(sys.stdin.buffer.read())
    import types
    module=types.ModuleType("kollection")
    sys.modules["kollection"]=module
    exec(compile(h["sdk"],"kollection.py","exec"),module.__dict__)
    module._host=h["config"]
    g={"__name__":"__main__","kollection":h["config"]}
    try:
        exec(compile(h["source"],"main.py","exec"),g)
    except Exception as e:
        line=next((f.lineno for f in reversed(traceback.extract_tb(e.__traceback__)) if f.filename=="main.py"),getattr(e,"lineno",0))
        print(json.dumps({"message":type(e).__name__+" (main.py:"+str(line)+")"}))
        sys.exit(1)
run()`

// Untrusted output is bounded, never interpreted as commands, and only
// explicit JSON log messages are retained. Discard raw stderr and tracebacks.
type logSink struct{
    redact []string
    buf []byte
    overflow bool
    key string
    write func(string)
    window time.Time
    count int
}
func maskOutput(msg,key string,secrets []string)string{
    msg=strings.ReplaceAll(msg,key,"[已隐藏]")
    for _,v:=range secrets{msg=strings.ReplaceAll(msg,v,"[已隐藏]")}
    return msg
}
func(s *logSink)Write(data []byte)(int,error){
    n:=len(data)
    for len(data)>0{
        end:=bytes.IndexByte(data,'\n')
        part:=data
        if end>=0{part=data[:end]}
        if len(s.buf)+len(part)>4096{s.overflow=true}
        if !s.overflow{s.buf=append(s.buf,part...)}
        if end<0{break}
        if time.Since(s.window)>=time.Second{s.window=time.Now();s.count=0}
        if !s.overflow&&s.count<10{
            var v struct{Message string `json:"message"`}
            if strictJSON(s.buf,&v)==nil&&v.Message!=""{
                msg:=maskOutput(v.Message,s.key,s.redact)
                text:=[]rune(strings.Join(strings.Fields(msg)," "))
                if len(text)>400{text=text[:400]}
                s.write(string(text))
                s.count++
            }
        }
        s.buf=s.buf[:0]
        s.overflow=false
        data=data[end+1:]
    }
    return n,nil
}

func(l *Library) startPlugin(owner,api string,p *candidate,permissions []string,m mapping,retry string,inputData *scanInput,options launchOptions,settings resolvedSettings,call *invocation)error{
    if len(l.running)>=8{return errInUse}
    key,grant,e:=l.issue(owner,p.Name,permissions,true)
    if e!=nil{return e}
    id:=p.ID
    run:=&instance{redact:settings.redact,key:key,mapping:m}
    started:=false
    defer func(){if !started{l.revoke(key)}}()
    job,e:=windows.CreateJobObject(nil,nil)
    if e!=nil{return errStartup}
    defer func(){if !started{windows.CloseHandle(job)}}()
    var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
    info.BasicLimitInformation.LimitFlags=windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
    if _,e=windows.SetInformationJobObject(job,windows.JobObjectExtendedLimitInformation,uintptr(unsafe.Pointer(&info)),uint32(unsafe.Sizeof(info)));e!=nil{return errStartup}

    input,send,e:=os.Pipe()
    if e!=nil{return errStartup}
    defer input.Close()
    defer func(){if !started{send.Close()}}()
    cmd:=exec.Command(pythonPath(),"-I","-B","-u","-X","utf8","-c",loader)
    cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
    cmd.Dir=os.TempDir()
    cmd.Env=[]string{}
    for _,name:=range []string{"SystemRoot","WINDIR","TEMP","TMP","PATH","USERPROFILE"}{
        if v:=os.Getenv(name);v!=""{cmd.Env=append(cmd.Env,name+"="+v)}
    }
    cmd.Stdin=input
    cmd.WaitDelay=time.Second
    cmd.Stdout=&logSink{redact:settings.redact,key:key,write:func(message string){
        l.Lock()
        defer l.Unlock()
        if l.running[id]==run{l.record(id,"output",message)}
    }}
    if e=cmd.Start();e!=nil{return errStartup}
    process,e:=windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,false,uint32(cmd.Process.Pid))
    if e==nil{
        e=windows.AssignProcessToJobObject(job,process)
        windows.CloseHandle(process)
    }
    if e!=nil{
        cmd.Process.Kill()
        go cmd.Wait()
        return errStartup
    }
    db:=l.sessions[owner].db
    run.task,e=l.beginTask(db,p,permissions,m,retry,inputData,options,call)
    if e!=nil{
        cmd.Process.Kill()
        go cmd.Wait()
        return e
    }
    if l.running==nil{l.running=map[string]*instance{}}
    l.running[id]=run
    var deadline *time.Timer
    if call!=nil{
        deadline=time.AfterFunc(2*time.Minute,func(){
            l.Lock()
            defer l.Unlock()
            if l.running[id]!=run{return}
            run.task.Status="failed"
            run.task.Message="能力调用超时"
            l.revoke(key)
        })
    }
    grant.cancel=func(){
        if deadline!=nil{deadline.Stop()}
        delete(l.running,id)
        windows.CloseHandle(job)
        l.finishTask(db,run.task)
        if l.flow!=nil&&call!=nil{go l.flowChildDone(run.task)}
    }
    started=true
    l.record(id,"info","已启动 · "+p.Version)
    config:=map[string]any{"settings":settings.values,"mapping":runtimeMapping(p.Bindings,m),"api":api,"token":key,"id":id,"permissions":permissions}
    if call!=nil{config["invocation"]=call.Request}
    if len(settings.derived)>0{config["derived"]=settings.derived}
    if len(p.Tools)>0{config["tools"]=p.directory}
    if inputData!=nil{
        config["tools"]=p.directory
        config["scan"]=inputData
    }
    go func(){
        defer send.Close()
        json.NewEncoder(send).Encode(map[string]any{"config":config,"sdk":sdk,"source":strings.TrimPrefix(string(p.script),"\ufeff")})
    }()
    go func(){
        err:=cmd.Wait()
        l.Lock()
        defer l.Unlock()
        if l.running[id]!=run{return}
        run.task.Status="completed"
        if err!=nil{
            run.task.Status="failed"
            if run.task.Scan==nil||run.task.Message==""{run.task.Message="进程异常退出 · "+cmd.ProcessState.String()}
        }
        if err==nil&&call!=nil{
            if run.pending==nil{
                run.task.Status="failed"
                run.task.Message="插件未提交调用结果"
            }else{run.task.Result=run.pending}
        }
        l.revoke(key)
        if run.task.Status=="failed"{
            l.record(id,"error",run.task.Message)
        }else{l.record(id,"info","运行完成，已撤销凭证")}
    }()
    return nil
}
