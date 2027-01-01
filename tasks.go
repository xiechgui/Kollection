package main

import (
    "crypto/sha256"
    "database/sql"
    "encoding/hex"
    "encoding/json"
    "net/http"
    "strings"
    "time"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

const taskDDL=`CREATE TABLE IF NOT EXISTS tasks(
    id TEXT PRIMARY KEY, config TEXT NOT NULL, snapshot TEXT NOT NULL, finished INTEGER NOT NULL
);`
type planVersion struct{
    ID string `json:"id"`
    Revision int `json:"revision"`
}
type planProgress struct{
    Name string `json:"name"`
    State string `json:"state"`
    Message string `json:"message"`
}
type scanInput struct{
    Progress []planProgress `json:"progress,omitempty"`
    Profiles []planVersion `json:"profiles,omitempty"`
    Path string `json:"path"`
    Recursive bool `json:"recursive"`
    Watch bool `json:"watch"`
}
type task struct{
    Workflow string `json:"workflow,omitempty"`
    Trace []stepTrace `json:"trace,omitempty"`
    Capability string `json:"capability,omitempty"`
    Output string `json:"output,omitempty"`
    Result json.RawMessage `json:"result,omitempty"`
    Caller string `json:"caller,omitempty"`
    launchOptions
    Scan *scanInput `json:"scan,omitempty"`
    ID string `json:"id"`
    Plugin string `json:"plugin"`
    Name string `json:"name"`
    Version string `json:"version"`
    Status string `json:"status"`
    Started time.Time `json:"started"`
    Ended *time.Time `json:"ended,omitempty"`
    Done int `json:"done"`
    Total int `json:"total"`
    Message string `json:"message"`
    Cooperative bool `json:"cooperative"`
    RetryOf string `json:"retryOf,omitempty"`
}
func configID(hash string,permissions []string,m mapping)string{
    data,_:=json.Marshal(pluginAction{Fingerprint:hash,Permissions:permissions,Mapping:m})
    sum:=sha256.Sum256(data)
    return hex.EncodeToString(sum[:])
}
func(l *Library) beginTask(db *sql.DB,p *candidate,rights []string,m mapping,retry string,input *scanInput,options launchOptions,call *invocation)(*task,error){
    t:=&task{launchOptions:options,ID:randomKey(16),Plugin:p.ID,Name:p.Name,Version:p.Version,Started:time.Now().UTC(),Status:"running",RetryOf:retry,Scan:input}
    if call!=nil{t.Capability,t.Output,t.Caller=call.ID,call.output,call.Caller}
    raw,_:=json.Marshal(t)
    _,e:=db.Exec("INSERT INTO tasks VALUES(?,?,?,0)",t.ID,configID(p.Fingerprint,rights,m),string(raw))
    return t,e
}
func(l *Library) finishTask(db *sql.DB,t *task){
    now:=time.Now().UTC()
    t.Ended=&now
    if t.Status!="failed"&&t.Status!="completed"{t.Status="cancelled"}
    raw,_:=json.Marshal(t)
    if _,e:=db.Exec("UPDATE tasks SET snapshot=?,finished=1 WHERE id=?",string(raw),t.ID);e!=nil{
        l.record(t.Plugin,"error","未能写入任务结果")
        return
    }
    db.Exec("DELETE FROM tasks WHERE finished=1 AND rowid NOT IN (SELECT rowid FROM tasks WHERE finished=1 ORDER BY rowid DESC LIMIT 100)")
}
// Running state always comes from the live process. A crash leaves only its
// initial snapshot, which must never trigger automatic execution on reopen.
func(l *Library) taskList(db *sql.DB)([]task,error){
    rows,e:=db.Query("SELECT snapshot FROM tasks ORDER BY rowid DESC LIMIT 109")
    if e!=nil{return nil,e}
    defer rows.Close()
    active,history:=[]task{},[]task{}
    if l.flow!=nil{active=append(active,l.flow.snapshot())}
    for _,run:=range l.running{active=append(active,*run.task)}
    for rows.Next(){
        var raw []byte
        var t task
        if e=rows.Scan(&raw);e!=nil{return nil,e}
        if strictJSON(raw,&t)!=nil{return nil,invalid}
        if l.flow!=nil&&l.flow.parent.ID==t.ID{continue}
        if run:=l.running[t.Plugin];run!=nil&&run.task.ID==t.ID{
            continue
        }else if len(history)<100{
            if t.Ended==nil{t.Status="interrupted"}
            history=append(history,t)
        }
    }
    return append(active,history...),rows.Err()
}
func(l *Library) progress(token string,r *http.Request)(any,error){
    for _,run:=range l.running{
        if run.key!=token{continue}
        var input struct{Plan int `json:"plan"`; State string `json:"state"`; Review bool `json:"review"`; Done int `json:"done"`; Total int `json:"total"`; Message string `json:"message"`}
        if body(r,&input)!=nil||input.Done<0||input.Total<0||input.Total>0&&input.Done>input.Total||
            len([]rune(input.Message))>160{return nil,invalid}
        t:=run.task
        t.Cooperative=true
        if input.Plan!=0{
            if !t.Plan||t.Scan==nil||input.Plan<1||input.Plan>len(t.Scan.Progress){return nil,invalid}
            row:=&t.Scan.Progress[input.Plan-1]
            if row.State=="confirmed"&&input.State=="review"{
                row.State="running"
                return map[string]bool{"confirmed":true},nil
            }
            switch input.State{case "review","running","failed","completed":default:return nil,invalid}
            row.State=input.State
            row.Message=maskOutput(input.Message,token,run.redact)
            return map[string]bool{"confirmed":false},nil
        }
        t.Done,t.Total=input.Done,input.Total
        t.Message=strings.Join(strings.Fields(maskOutput(input.Message,token,run.redact))," ")
        if t.Status=="pausing"{t.Status="paused"}
        if input.Review&&t.Status=="running"{
            if run.approved{run.approved=false}else{t.Status="review"}
        }
        return map[string]bool{"paused":t.Status=="paused"||t.Status=="review"},nil
    }
    return nil,forbidden
}
func(l *Library) tasks(db *sql.DB,dir,token,path string,r *http.Request,g *lease)(any,error){
    if g!=nil{
        if g.Managed&&path=="tasks/progress"&&r.Method=="POST"{return l.progress(token,r)}
        return nil,forbidden
    }
    if path=="tasks"&&r.Method=="GET"{return l.taskList(db)}
    parts:=strings.Split(path,"/")
    if len(parts)!=3||r.Method!="POST"{return nil,c.Missing}
    id,op:=parts[1],parts[2]
    if l.flow!=nil&&l.flow.parent.ID==id{return l.controlFlow(token,op)}
    if op=="retry"{
        var raw []byte
        var digest string
        var t task
        if e:=db.QueryRow("SELECT snapshot,config FROM tasks WHERE id=?",id).Scan(&raw,&digest);e!=nil{return nil,c.Missing}
        if strictJSON(raw,&t)!=nil{return nil,invalid}
        if t.Workflow!=""||t.Capability!=""||t.Status=="completed"||l.running[t.Plugin]!=nil{return nil,errInUse}
        all,e:=installed(db)
        if e!=nil{return nil,e}
        p:=all[t.Plugin]
        if p==nil||configID(p.Fingerprint,p.Approved,p.Mapping)!=digest{return nil,errReview}
        a:=pluginAction{launchOptions:t.launchOptions,Fingerprint:p.Fingerprint,Permissions:p.Approved,Mapping:p.Mapping,retryOf:t.ID,Scan:t.Scan}
        if e=l.changePlugin(db,dir,"http://"+r.Host+"/api/v1",token,t.Plugin,"start",a);e!=nil{return nil,e}
        run:=l.running[t.Plugin]
        if run==nil||run.task==nil{return nil,errProfile}
        return *run.task,nil
    }
    for plugin,run:=range l.running{
        t:=run.task
        if t.ID!=id{continue}
        switch{
        case op=="confirm-plan"&&t.Plan&&t.Scan!=nil&&t.Status=="running":
            var choice struct{Plan int `json:"plan"`}
            if body(r,&choice)!=nil||choice.Plan<1||choice.Plan>len(t.Scan.Progress){return nil,invalid}
            row:=&t.Scan.Progress[choice.Plan-1]
            if row.State!="review"{return nil,errInUse}
            row.State="confirmed"
        case op=="confirm"&&t.Status=="review":run.approved=true;t.Status="running"
        case op=="cancel":l.stopPlugin(plugin)
        case op=="pause"&&t.Cooperative&&t.Status=="running":t.Status="pausing"
        case op=="resume"&&(t.Status=="pausing"||t.Status=="paused"):t.Status="running"
        default:return nil,errInUse
        }
        return *t,nil
    }
    return nil,c.Missing
}
