package main

import (
    "database/sql"
    "net/http"
    "encoding/json"
    c "github.com/xiechgui/Kollection/internal/catalog"
)

// Library lock held. Project only path data for the requested page. Counts and
// volume aggregates are independent of the search and only needed on refresh.
func filePage(db *sql.DB,r *http.Request)(any,error){
    var q struct{Tab,Term,After,Tag string; Summary bool; Revision int64}
    if r.Method!="POST"||body(r,&q)!=nil||len(q.Term)>1024||len(q.After)>128{return nil,invalid}
    plugins,e:=installed(db)
    if e!=nil{return nil,e}
    schema,e:=c.Definitions(db)
    if e!=nil{return nil,e}
    if q.After!=""&&q.Revision!=schema.Revision{return nil,c.Conflict}
    var f map[string]string
    for _,p:=range plugins{
        if p.FileImport!=nil&&p.Mapping["file"].Tag==q.Tag&&checkMapping(schema,p.Bindings,p.Mapping)==nil{
            f=p.Mapping["file"].Fields
            break
        }
    }
    if f==nil{return nil,errMapping}
    const from=` FROM entries x JOIN items i ON i.id=x.item WHERE x.property=:fp `
    const pending=`(EXISTS(SELECT 1 FROM entries s WHERE s.item=i.id AND
        (s.property=:pending OR (s.property=:status AND s.scalar IN ('丢失','读取失败','离线','待处理'))))
        OR NOT EXISTS(SELECT 1 FROM entries l WHERE l.item=i.id AND l.property=:loc)
        OR EXISTS(SELECT 1 FROM entries l WHERE l.item=i.id AND l.property=:loc AND
           CASE WHEN json_valid(l.scalar) THEN
           json_type(l.scalar,'$.path') IS NOT 'text' OR json_type(l.scalar,'$.vol') IS NOT 'text'
           OR json_type(l.scalar,'$.sig') IS NOT 'text' OR json_type(l.scalar,'$.size') IS NOT 'integer'
           OR json_type(l.scalar,'$.state') IS NOT 'text' OR json_type(l.scalar,'$.modified') IS NOT 'text'
           OR json_type(l.scalar,'$.created') IS NOT 'text'
           ELSE 1 END))`
    const copies=`EXISTS(SELECT 1 FROM entries s WHERE s.item=i.id AND s.property=:loc AND s.position=1)`
    args:=[]any{sql.Named("fp",f["fingerprint"]),sql.Named("loc",f["locations"]),sql.Named("pending",f["pending"]),sql.Named("status",f["status"])}
    out:=map[string]any{"revision":schema.Revision}
    if q.Summary{
        var total,queue,multi int
        e=db.QueryRow("SELECT count(*),count(*) FILTER(WHERE "+pending+"),count(*) FILTER(WHERE "+copies+")"+from,args...).Scan(&total,&queue,&multi)
        if e!=nil{return nil,e}
        out["count"],out["queue"],out["copies"]=total,queue,multi
        disks:=[]map[string]any{}
        rows,err:=db.Query(`WITH paths AS (SELECT CASE WHEN json_valid(scalar) THEN scalar ELSE '{}' END AS d FROM entries WHERE property=?)
          SELECT json_extract(d,'$.vol'),group_concat(DISTINCT substr(json_extract(d,'$.path'),1,2)),
          count(*),total(json_extract(d,'$.size')),count(*) FILTER(WHERE json_extract(d,'$.state')!='离线')
          FROM paths WHERE json_type(d,'$.vol')='text' AND json_type(d,'$.path')='text' GROUP BY 1`,f["locations"])
        if err!=nil{return nil,err}
        defer rows.Close()
        for rows.Next(){
            var id,mounts string
            var count,active int
            var size float64
            if err=rows.Scan(&id,&mounts,&count,&size,&active);err!=nil{return nil,err}
            disks=append(disks,map[string]any{"id":id,"mounts":mounts,"count":count,"active":active,"bytes":size})
        }
        if err=rows.Err();err!=nil{return nil,err}
        out["drives"]=disks
    }
    if q.Tab=="disks"{return out,nil}
    condition:=pending
    if q.Tab=="copies"{condition=copies;args=args[:3]}else if q.Tab!="queue"{return nil,invalid}
    stmt:=`SELECT i.id,i.name,i.revision,
        (SELECT json_group_array(scalar ORDER BY position) FROM entries WHERE item=i.id AND property=:loc),
        (SELECT json_group_array(scalar ORDER BY position) FROM entries WHERE item=i.id AND property=:pending)`+
        from+" AND x.item>:after AND "+condition
    args=append(args,sql.Named("after",q.After))
    if q.Term!=""{
        stmt+=` AND (instr(lower(i.name),lower(:term))>0 OR EXISTS(
            SELECT 1 FROM entries y WHERE y.item=i.id AND y.property IN (:path,:pending) AND
            instr(lower(CASE WHEN y.property=:pending AND json_valid(y.scalar) THEN json_extract(y.scalar,'$.path') ELSE y.scalar END),lower(:term))>0))`
        args=append(args,sql.Named("path",f["path"]),sql.Named("term",q.Term))
    }
    rows,e:=db.Query(stmt+" ORDER BY x.item LIMIT 51",args...)
    if e!=nil{return nil,e}
    defer rows.Close()
    items:=[]map[string]any{}
    for rows.Next(){
        if len(items)==50{out["next"]=items[49]["id"];break}
        var id,name string
        var rev int64
        var locs,issues []byte
        if e=rows.Scan(&id,&name,&rev,&locs,&issues);e!=nil{return nil,e}
        items=append(items,map[string]any{"id":id,"name":name,"revision":rev,"locations":json.RawMessage(locs),"pending":json.RawMessage(issues)})
    }
    out["items"]=items
    return out,rows.Err()
}
