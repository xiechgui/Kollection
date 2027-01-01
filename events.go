package main

import (
    "encoding/json"
    "fmt"
    "net/http"
    "time"

    "github.com/xiechgui/Kollection/internal/catalog"
)

type event struct {
    Revision int64 `json:"revision"`
    Source string `json:"source"`
    Changes []catalog.Change `json:"changes"`
}

// Called only after commit, while holding the library mutex. A stalled client
// must resync from the new revision, never hold up a writer.
func(l *Library) publish(r *catalog.Receipt,source string){
    if len(source)>80{source=""}
    msg:=event{r.Revision,source,r.Results}
    for ch:=range l.streams{
        select{
        case ch<-msg:
        default:delete(l.streams,ch);close(ch)
        }
    }
}

// Takes ownership of the lock and releases it before writing to the network.
func(l *Library) listen(w http.ResponseWriter,r *http.Request,token string,sess Session){
    if l.streams==nil{l.streams=map[chan event]string{}}
    if len(l.streams)>=32{l.Unlock();problem(w,errInUse);return}
    var revision int64
    if err:=sess.db.QueryRow("SELECT revision FROM catalog").Scan(&revision);err!=nil{
        l.Unlock();problem(w,err);return
    }
    ch:=make(chan event,16)
    l.streams[ch]=token
    l.Unlock()
    defer func(){l.Lock();delete(l.streams,ch);l.Unlock()}()
    w.Header().Set("Content-Type","text/event-stream")
    controller:=http.NewResponseController(w)
    send:=func(kind string,revision int64,payload any)error{
        data,e:=json.Marshal(payload)
        if e!=nil{return e}
        controller.SetWriteDeadline(time.Now().Add(10*time.Second))
        if _,e=fmt.Fprintf(w,"event: %s\nid: %d\ndata: %s\n\n",kind,revision,data);e!=nil{return e}
        return controller.Flush()
    }
    if send("ready",revision,map[string]int64{"revision":revision})!=nil{return}
    tick:=time.NewTicker(20*time.Second)
    defer tick.Stop()
    for{
        select{
        case <-r.Context().Done():return
        case msg,ok:=<-ch:
            if !ok{return}
            l.Lock()
            _,_,live:=l.access(token)
            active:=l.streams[ch]==token&&live
            l.Unlock()
            if !active||send("commit",msg.Revision,msg)!=nil{return}
            revision=msg.Revision
        case <-tick.C:
            if send("heartbeat",revision,nil)!=nil{return}
        }
    }
}
