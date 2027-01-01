package main

import (
    "bufio"
    "encoding/json"
    "fmt"
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
    "time"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

func apiTest(t *testing.T)(*Shelf,string){
    t.Helper()
    s,e:=openShelf(t.TempDir())
    if e!=nil{t.Fatal(e)}
    t.Cleanup(s.close)
    return s,shelfOpen(t,s,"public","")
}

func TestBatchQueryAndLinks(t *testing.T){
    s,token:=apiTest(t)
    out:=call(t,s,token,"POST","commands",`{
      "revision":0,"atomic":true,"operations":[
        {"op":"tag.create","as":"work","tag":{"name":"作品"}},
        {"op":"tag.create","as":"book","tag":{"name":"图书","parent":"$work"}},
        {"op":"property.create","as":"author","property":{"name":"作者","owner":"$work","kind":"reference","mode":"list","extras":["署名"]}},
        {"op":"property.create","as":"rating","property":{"name":"评分","owner":"$work","kind":"integer","mode":"set"}},
        {"op":"item.create","as":"person","name":"青川"},
        {"op":"item.create","as":"a","name":"A","tags":["$book"],"values":{"$rating":[{"text":"2"},{"text":"10"}],"$author":[{"target":"$person","extras":["山川"]}]}},
        {"op":"item.create","as":"b","name":"B","tags":["$book"],"values":{"$rating":[{"text":"5"}]}}
      ]}`,200)
    var result c.Receipt
    if json.Unmarshal([]byte(out),&result)!=nil||result.Revision!=1||len(result.Results)!=7{t.Fatal(out)}
    ids:=map[string]string{}
    for _,v:=range result.Results{ids[v.Alias]=v.ID}
    query:=func(raw string,total int)string{
        t.Helper()
        data:=call(t,s,token,"POST","query",raw,200)
        var page c.Page
        if json.Unmarshal([]byte(data),&page)!=nil||page.Total!=total{t.Fatal(data)}
        return data
    }
    data:=query(fmt.Sprintf(`{"where":{"and":[{"tag":"%s","includeChildren":true},{"property":"%s","op":"between","value":[4,8]}]},"select":{"fields":["name"]}}`,ids["work"],ids["rating"]),1)
    if !strings.Contains(data,`"name":"B"`)||strings.Contains(data,`"tags"`){t.Fatal(data)}
    data=query(fmt.Sprintf(`{"where":{"references":"%s"},"expand":[{"property":"%s","extras":true}]}`,ids["person"],ids["author"]),1)
    if !strings.Contains(data,"青川")||!strings.Contains(data,"山川"){t.Fatal(data)}
    query(`{"where":{"search":"山川"}}`,1)
    query(`{"where":{"search":"作品"}}`,2)
    query(fmt.Sprintf(`{"where":{"property":"%s","op":"containsAll","value":[10,2]}}`,ids["rating"]),1)
    query(`{"where":{"search":"' OR 1=1 --"}}`,0)
    call(t,s,token,"POST","query",`{"where":{"and":[]}}`,400)
    call(t,s,token,"POST","query",`{"orderBy":[{"field":"name; DROP TABLE items","direction":"asc"}]}`,400)
    if !strings.Contains(call(t,s,token,"GET","items/"+ids["person"],"",200),ids["a"]){t.Fatal("missing incoming link")}
    call(t,s,token,"PATCH","items/"+ids["a"],`{"revision":1,"name":"New A"}`,200)
    if !strings.Contains(call(t,s,token,"GET","items/"+ids["a"],"",200),"山川"){t.Fatal("PATCH lost values")}
    call(t,s,token,"PATCH","items/"+ids["b"],`{"revision":1,"name":"New B"}`,200)
    call(t,s,token,"PATCH","items/"+ids["a"],`{"revision":1,"name":"Stale"}`,409)
}

func TestRollbackAndPagination(t *testing.T){
    s,key:=apiTest(t)
    call(t,s,key,"POST","commands",`{"atomic":true,"operations":[{"op":"item.create","name":"rollback"},{"op":"item.create","name":"bad","tags":["$missing"]}]}`,400)
    call(t,s,key,"POST","commands",`{"atomic":false,"operations":[{"op":"item.create","name":"bad"}]}`,400)
    call(t,s,key,"POST","items",`{"title":"old field"}`,400)
    call(t,s,key,"POST","items",`{"name":"A"}`,200)
    call(t,s,key,"POST","items",`{"name":"B"}`,200)
    var a,b c.Page
    if json.Unmarshal([]byte(call(t,s,key,"GET","items?limit=1","",200)),&a)!=nil||a.Total!=2||a.Next==""||a.Revision!=2{t.Fatal(a)}
    if json.Unmarshal([]byte(call(t,s,key,"GET","items?limit=1&cursor="+a.Next,"",200)),&b)!=nil||b.Next!=""||a.Items[0]["id"]==b.Items[0]["id"]{t.Fatal(b)}
    call(t,s,key,"POST","items",`{"name":"C"}`,200)
    call(t,s,key,"GET","items?limit=1&cursor="+a.Next,"",409)
    call(t,s,key,"POST","tags",`{"name":"stale"}`,409,"1")
}

func TestEventsAndLock(t *testing.T){
    s,key:=apiTest(t)
    server:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer server.Close()
    r,_:=http.NewRequest("GET",server.URL+"/api/v1/events",nil)
    r.Header.Set("X-Session",key)
    client:=server.Client()
    client.Timeout=5*time.Second
    response,e:=client.Do(r)
    if e!=nil{t.Fatal(e)}
    defer response.Body.Close()
    input:=bufio.NewScanner(response.Body)
    read:=func()string{
        var chunk string
        for input.Scan(){if input.Text()==""{break};chunk+=input.Text()}
        return chunk
    }
    if !strings.Contains(read(),"ready"){t.Fatal("subscription unavailable")}
    call(t,s,key,"POST","items",`{"name":""}`,400)
    call(t,s,key,"POST","items",`{"name":"secretname"}`,200)
    msg:=read()
    if !strings.Contains(msg,"item.created")||!strings.Contains(msg,"integration-test")||strings.Contains(msg,"secretname"){t.Fatal(msg)}
    call(t,s,key,"POST","lock","",204)
    if input.Scan()||input.Err()!=nil{t.Fatal("stream not closed",input.Err())}
}

func TestContractAndOrigin(t *testing.T){
    s,key:=apiTest(t)
    spec:=call(t,s,"","GET","openapi.json","",200)
    if !json.Valid([]byte(spec))||!strings.Contains(spec,"3.1.0"){t.Fatal("contract")}
    for _,path:=range []string{"libraries","items","events"}{
        r:=httptest.NewRequest("GET","http://localhost/api/v1/"+path,nil)
        r.Header.Set("Origin","https://example.org")
        r.Header.Set("X-Session",key)
        w:=httptest.NewRecorder()
        s.v1(w,r)
        if w.Code!=403{t.Fatal(path)}
    }
}

func TestStreamProjectionAndInternalSearch(t *testing.T){
    s,key:=apiTest(t)
    ids:=mappingFixture(t,s,key,"books")
    app:=s.find("public").app
    db:=app.sessions[key].db
    if _,e:=db.Exec("INSERT INTO search_exclusions VALUES(?)",ids["text"]);e!=nil{t.Fatal(e)}
    for _,name:=range []string{"one","two","three"}{
        call(t,s,key,"POST","items",fmt.Sprintf(`{"name":"%s","tags":["%s"],"values":{"%s":[{"text":"sig"}],"%s":[{"text":"visible"}]}}`,name,ids["book"],ids["text"],ids["tags"]),200)
    }
    for word,n:=range map[string]int{"sig":0,"visible":3}{
        var page c.Page
        raw:=call(t,s,key,"POST","query",fmt.Sprintf(`{"where":{"search":"%s"}}`,word),200)
        if json.Unmarshal([]byte(raw),&page)!=nil||page.Total!=n{t.Fatal(raw)}
    }
    var page c.Page
    raw:=call(t,s,key,"POST","query",fmt.Sprintf(`{"limit":2,"stream":true,"select":{"fields":["id"],"properties":[%q]}}`,ids["tags"]),200)
    if json.Unmarshal([]byte(raw),&page)!=nil||page.Next==""||len(page.Items)!=2||strings.Contains(raw,"sig")||!strings.Contains(raw,"visible"){t.Fatal(raw)}
    call(t,s,key,"POST","items",`{"name":"new"}`,200)
    call(t,s,key,"POST","query",fmt.Sprintf(`{"stream":true,"cursor":%q}`,page.Next),409)
    call(t,s,key,"POST","query",fmt.Sprintf(`{"stream":true,"live":true,"cursor":%q}`,page.Next),200)
}

func TestPollDoesNotRenewSession(t *testing.T){
    s,key:=apiTest(t)
    book:=s.find("public")
    book.Hidden=true
    l:=book.app
    // Model a protected session with one minute remaining. Back-to-back
    // httptest requests can have the same timestamp on Windows.
    sess:=l.sessions[key]
    before:=time.Now().Add(time.Minute)
    sess.until=before
    l.sessions[key]=sess
    for _,p:=range []string{"plugins/status","tasks"}{call(t,s,key,"GET",p,"",200)}
    if !l.sessions[key].until.Equal(before){t.Fatal("passive refresh")}
    call(t,s,key,"POST","activity","{}",200)
    remaining:=time.Until(l.sessions[key].until)
    if remaining<9*time.Minute||remaining>idle{t.Fatal("unexpected renewal",remaining)}
}
