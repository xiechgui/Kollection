package main

import (
    "encoding/json"
    "net/http"
    "net/http/httptest"
    "os/exec"
    "strings"
    "testing"
)

// Exercise the SDK downloaded from the application without the managed host.
func TestStandalonePythonSDK(t *testing.T){
    s,owner:=apiTest(t)
    srv:=httptest.NewServer(http.HandlerFunc(s.v1))
    defer srv.Close()
    writer,_:=grantFor(t,s,owner,"item.create","item.read","item.update","item.delete","schema.read","events.subscribe","resource.read","resource.write","resource.delete")
    reader,_:=grantFor(t,s,owner,"item.read")
    data,_:=json.Marshal([]string{srv.URL+"/api/v1",writer,reader})
    cmd:=exec.Command(pythonPath(),"-I","-B","-X","utf8","-c",`
import json, sys, tempfile, pathlib, importlib.util
from urllib.request import build_opener, ProxyHandler
api, key, read = json.load(sys.stdin)
with tempfile.TemporaryDirectory() as tmp:
    path = pathlib.Path(tmp) / "kollection.py"
    with build_opener(ProxyHandler({})).open(api+"/sdk/kollection.py") as r:
        path.write_bytes(r.read())
    spec = importlib.util.spec_from_file_location("kollection",path)
    sdk = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(sdk)
    client = sdk.Client(api,key)
    assert client.schema()["total"] == 0
    events = client.events()
    assert next(events)[0] == "ready"
    created = client.create("first")
    assert next(events)[1]["changes"][0]["id"] == created["id"]
    events.close()
    client.commands([{"op":"item.create","name":"second"},{"op":"item.create","name":"third"}])
    assert len(list(client.items(limit=1))) == 3
    obj = client.create("with files")
    oid = obj["id"]
    link = client.link(oid, obj["revision"], "web", "https://example.org/info")
    file = client.attach(oid, link["revision"], "笔记.txt", b"hello")
    assert client.content(file["resource"]) == b"hello"
    assert len(client.resources(oid)["resources"]) == 2
    renamed = client.edit_resource(oid, file["revision"], file["resource"], name="Notes")
    removed = client.remove_resource(oid, renamed["revision"], file["resource"])
    client.delete(oid, removed["revision"])
    item = client.get(created["id"])
    result = client.update(item["id"],item["revision"],name="edited")
    try:
        client.update(item["id"],item["revision"],name="stale")
    except sdk.Conflict as e:
        assert e.status == 409
    else:
        raise AssertionError("conflict expected")
    try:
        sdk.Client(api,read).delete(item["id"],result["revision"])
    except sdk.AccessDenied as e:
        assert e.status == 403
    else:
        raise AssertionError("denial expected")
    client.delete(item["id"],result["revision"])
    assert client.query()["total"] == 2
`)
    cmd.Stdin=strings.NewReader(string(data))
    if result,e:=cmd.CombinedOutput();e!=nil{t.Fatalf("%v: %s",e,result)}
}
