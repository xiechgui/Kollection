package main

import (
    "database/sql"
    "encoding/json"
    "errors"
    "fmt"
    "net/http"
    "strings"
    "time"

    capdef "github.com/xiechgui/Kollection/internal/capability"
    c "github.com/xiechgui/Kollection/internal/catalog"
    wf "github.com/xiechgui/Kollection/internal/workflow"
)

const workflowDDL=`CREATE TABLE IF NOT EXISTS workflows(
    id TEXT PRIMARY KEY, name TEXT NOT NULL COLLATE NOCASE UNIQUE,
    revision INTEGER NOT NULL, spec TEXT NOT NULL
);`
var errFlow=errors.New("invalid workflow")
var errFlowBusy=errors.New("workflow already running")

type flowStep struct{
    wf.Node
    launchOptions
    Plugin string `json:"plugin"`
    Capability string `json:"capability"`
    Fingerprint string `json:"fingerprint"`
    Approval string `json:"approval"`
}
type workflow struct{
    ID string `json:"id"`
    Revision int `json:"revision"`
    Name string `json:"name"`
    Steps []flowStep `json:"steps"`
}
type stepTrace struct{
    Name string `json:"name"`
    Status string `json:"status"`
    Task string `json:"task,omitempty"`
}
type execution struct{
    owner,dir,api,input string
    plan workflow
    results wf.Results
    parent *task
}

func(f *execution) snapshot()task{
    t:=*f.parent
    t.Trace=append([]stepTrace(nil),t.Trace...)
    return t
}

func readWorkflow(db *sql.DB,id string,revision int)(workflow,error){
    var plan workflow
    var raw []byte
    if e:=db.QueryRow("SELECT spec FROM workflows WHERE id=? AND revision=?",id,revision).Scan(&raw);e!=nil{
        if e==sql.ErrNoRows{return plan,c.Conflict}
        return plan,e
    }
    if strictJSON(raw,&plan)!=nil||plan.ID!=id||plan.Revision!=revision{return plan,errFlow}
    return plan,nil
}

func (s flowStep) approved(p *installation)bool{
    return p!=nil&&s.Fingerprint==p.Fingerprint&&s.Approval==configID(p.Fingerprint,p.Approved,p.Mapping)
}

// Validate all providers before starting any work. Execution checks the
// actual provider again immediately before launching each child.
func (plan workflow) check(db *sql.DB,dir string,value *string)([]stepTrace,error){
    if plan.Name==""||len([]rune(plan.Name))>80||strings.ContainsAny(plan.Name,"\r\n\x00")||
        len(plan.Steps)==0||len(plan.Steps)>16{return nil,errFlow}
    plugins,e:=installed(db)
    if e!=nil{return nil,e}
    schema,e:=c.Definitions(db)
    if e!=nil{return nil,e}
    prior:=map[string]bool{}
    cache:=map[string]*candidate{}
    trace:=[]stepTrace{}
    for _,s:=range plan.Steps{
        if !s.Node.Valid(prior)||len(s.Overrides)!=0{return nil,errFlow}
        prior[s.Key]=true
        old:=plugins[s.Plugin]
        if !s.approved(old){return nil,errReview}
        p:=cache[s.Plugin]
        if p==nil{
            p,e=readPackage(dir,s.Plugin)
            if e!=nil||p.Fingerprint!=s.Fingerprint{return nil,errReview}
            if e=checkMapping(schema,p.Bindings,old.Mapping);e!=nil{return nil,e}
            cache[s.Plugin]=p
        }
        if _,e=p.resolve(db,s.launchOptions);e!=nil{return nil,e}
        var spec capdef.Spec
        for _,d:=range p.Capabilities{if d.ID==s.Capability{spec=d;break}}
        if spec.ID==""||(spec.Input=="none")!=(s.Input.Source=="none")||
            s.Input.Source=="fixed"&&!spec.Accepts(s.Input.Value)||
            s.Input.Source=="run"&&value!=nil&&!spec.Accepts(*value){return nil,errFlow}
        trace=append(trace,stepTrace{Name:spec.Name,Status:"pending"})
    }
    return trace,nil
}

func saveWorkflow(db *sql.DB,dir string,plan workflow)(any,error){
    plan.Name=strings.TrimSpace(plan.Name)
    if _,e:=plan.check(db,dir,nil);e!=nil{return nil,e}
    var n int
    if e:=db.QueryRow("SELECT COUNT(*) FROM workflows WHERE name=? AND id<>?",plan.Name,plan.ID).Scan(&n);e!=nil{return nil,e}
    if n!=0{return nil,c.Duplicate}
    create:=plan.ID==""
    if create{
        if plan.Revision!=0{return nil,errFlow}
        plan.ID=randomKey(16)
    }else if plan.Revision<1{return nil,errFlow}
    plan.Revision++
    raw,e:=json.Marshal(plan)
    if e!=nil||len(raw)>128<<10{return nil,errFlow}
    if create{
        _,e=db.Exec("INSERT INTO workflows VALUES(?,?,?,?)",plan.ID,plan.Name,plan.Revision,string(raw))
    }else{
        var res sql.Result
        res,e=db.Exec("UPDATE workflows SET name=?,revision=?,spec=? WHERE id=? AND revision=?",plan.Name,plan.Revision,string(raw),plan.ID,plan.Revision-1)
        if e==nil{if n,_:=res.RowsAffected();n!=1{return nil,c.Conflict}}
    }
    return plan,e
}

func(l *Library) workflows(db *sql.DB,dir,owner,path string,r *http.Request)(any,error){
    if path=="workflows"&&r.Method=="GET"{
        rows,e:=db.Query("SELECT spec FROM workflows ORDER BY name")
        if e!=nil{return nil,e}
        defer rows.Close()
        out:=[]workflow{}
        for rows.Next(){
            var raw []byte
            var plan workflow
            if e=rows.Scan(&raw);e!=nil{return nil,e}
            if strictJSON(raw,&plan)!=nil{return nil,errFlow}
            out=append(out,plan)
        }
        return out,rows.Err()
    }
    if r.Method!="POST"{return nil,c.Missing}
    if path=="workflows"{
        var plan workflow
        if body(r,&plan)!=nil{return nil,errFlow}
        return saveWorkflow(db,dir,plan)
    }
    parts:=strings.Split(path,"/")
    if len(parts)!=3{return nil,c.Missing}
    var req struct{
        Revision int `json:"revision"`
        Value string `json:"value"`
    }
    if body(r,&req)!=nil||len(req.Value)>8192{return nil,errFlow}
    plan,e:=readWorkflow(db,parts[1],req.Revision)
    if e!=nil{return nil,e}
    if parts[2]=="delete"{
        if l.flow!=nil&&l.flow.plan.ID==plan.ID{return nil,errFlowBusy}
        _,e=db.Exec("DELETE FROM workflows WHERE id=? AND revision=?",plan.ID,plan.Revision)
        return map[string]bool{"ok":e==nil},e
    }
    if parts[2]!="run"{return nil,c.Missing}
    if l.flow!=nil{return nil,errFlowBusy}
    trace,e:=plan.check(db,dir,&req.Value)
    if e!=nil{return nil,e}
    t:=&task{ID:randomKey(16),Workflow:plan.ID,Trace:trace,Version:fmt.Sprint(plan.Revision),
        Name:plan.Name,Started:time.Now().UTC(),Status:"running",Total:len(trace),Cooperative:true}
    raw,_:=json.Marshal(t)
    if _,e=db.Exec("INSERT INTO tasks VALUES(?,?,?,0)",t.ID,"workflow",string(raw));e!=nil{return nil,e}
    l.flow=&execution{owner,dir,"http://"+r.Host+"/api/v1",req.Value,plan,wf.Results{},t}
    execution:=l.flow
    l.advanceFlow(false)
    return execution.snapshot(),nil
}

func(l *Library) endFlow(status,msg string){
    f:=l.flow
    t:=f.parent
    l.flow=nil
    t.Status,t.Message=status,msg
    if t.Done<t.Total{
        step:=&t.Trace[t.Done]
        step.Status=status
        if run:=l.running[f.plan.Steps[t.Done].Plugin];run!=nil&&step.Task==run.task.ID{l.revoke(run.key)}
    }
    l.finishTask(l.sessions[f.owner].db,t)
}

func(l *Library) checkpointFlow(){
    f:=l.flow
    raw,_:=json.Marshal(f.parent)
    if _,e:=l.sessions[f.owner].db.Exec("UPDATE tasks SET snapshot=? WHERE id=?",string(raw),f.parent.ID);e!=nil{
        l.endFlow("failed","无法保存工作流进度")
    }
}

// Called under the library lock. A pause takes effect at a step boundary.
func(l *Library) advanceFlow(confirmed bool){
    f:=l.flow
    t:=f.parent
    db:=l.sessions[f.owner].db
    for t.Done<t.Total{
        i:=t.Done
        s,trace:=f.plan.Steps[i],&t.Trace[i]
        if !f.results.Matches(s.When){
            trace.Status="skipped"
            t.Done++
            continue
        }
        if _,_,ok:=l.access(f.owner);!ok{l.endFlow("cancelled","会话已关闭");return}
        if s.Confirm&&!confirmed{
            trace.Status="review"
            t.Status,t.Message="review","等待确认 · "+trace.Name
            l.checkpointFlow()
            return
        }
        value,ok:=f.results.Resolve(s.Input,f.input)
        if !ok{l.endFlow("failed","找不到可传递的字段 · "+s.Input.Field);return}
        all,e:=installed(db)
        p:=all[s.Plugin]
        if e!=nil||!s.approved(p){l.endFlow("failed","插件授权或映射已变更，请重新选择能力");return}
        call:=&invocation{Request:capdef.Request{ID:s.Capability,Value:value}}
        a:=pluginAction{Fingerprint:s.Fingerprint,Mapping:p.Mapping,Permissions:p.Approved,launchOptions:s.launchOptions,call:call}
        if e=l.changePlugin(db,f.dir,f.api,f.owner,s.Plugin,"start",a);e!=nil{
            msg:="步骤启动失败，请检查输入、插件和配置"
            switch e{
            case errInUse:msg="插件正被占用"
            case errReview,errMapping,errProfile:msg="授权、映射或配置已变化"
            case errPython:msg="未找到 Python"
            case invalid:msg="输入不符合能力要求"
            }
            l.endFlow("failed",trace.Name+" · "+msg)
            return
        }
        child:=l.running[s.Plugin].task
        trace.Status,trace.Task="running",child.ID
        t.Status,t.Message="running","正在执行 · "+trace.Name
        l.checkpointFlow()
        return
    }
    l.endFlow("completed","工作流已完成")
}

// Schedule after the child exits and its lease has been removed. Never
// resume an old workflow after cancellation, replacement or a library lock.
func(l *Library) flowChildDone(child *task){
    l.Lock()
    defer l.Unlock()
    f:=l.flow
    if f==nil{return}
    t:=f.parent
    if t.Done>=t.Total||t.Trace[t.Done].Task!=child.ID{return}
    if child.Status!="completed"{
        if child.Status=="cancelled"{l.endFlow("cancelled","步骤已取消")}else{l.endFlow("failed",t.Trace[t.Done].Name+" · "+child.Message)}
        return
    }
    var result map[string]any
    if strictJSON(child.Result,&result)!=nil{l.endFlow("failed","步骤结果无效");return}
    f.results[f.plan.Steps[t.Done].Key]=result
    t.Trace[t.Done].Status="completed"
    t.Done++
    if t.Status=="pausing"&&t.Done<t.Total{
        t.Status,t.Message="paused","已在步骤之间暂停"
        l.checkpointFlow()
        return
    }
    l.advanceFlow(false)
}

func(l *Library) controlFlow(owner,op string)(any,error){
    f:=l.flow
    if f.owner!=owner{return nil,forbidden}
    t:=f.parent
    switch{
    case op=="cancel":l.endFlow("cancelled","已取消工作流")
    case op=="confirm"&&t.Status=="review":l.advanceFlow(true)
    case op=="pause"&&t.Status=="running":
        t.Status,t.Message="pausing","当前步骤完成后暂停"
        l.checkpointFlow()
    case op=="resume"&&t.Status=="paused":l.advanceFlow(false)
    case op=="resume"&&t.Status=="pausing":
        t.Status,t.Message="running","继续执行"
        l.checkpointFlow()
    default:return nil,errInUse
    }
    return f.snapshot(),nil
}
