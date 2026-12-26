# Kollection 本机 API · 1.0.0-alpha.2

基础地址取程序启动时输出的本机地址并追加 `/api/v1`。以下路径均相对于它。[接口定义](openapi.json) 也可以通过 GET /openapi.json 获取。所有请求设置 X-Kollection-Client 作为客户端标识，例如 python-local。请求体使用 application/json。浏览器只允许同源访问。

## 试用

下面的 Python 示例仅查询普通库。将地址改为启动时显示的地址。已加密的库需要在 unlock 请求中提供 password。请勿将口令或会话写入代码、日志或 URL。

```python
import json
from urllib.request import Request, urlopen

root = "http://127.0.0.1:5279/api/v1"
headers = {"X-Kollection-Client": "python-local", "Content-Type": "application/json"}

def request(path, data=None):
    body = None if data is None else json.dumps(data).encode()
    with urlopen(Request(root + path, body, headers), timeout=10) as r:
        return json.load(r) if r.status != 204 else None

books = request("/libraries")
book = next(b for b in books if b["ID"] == "public" and not b["Encrypted"])
session = request("/libraries/" + book["ID"] + "/unlock", {})
headers["X-Session"] = session["Token"]
try:
    print(request("/schema")["total"])
    print(request("/query", {"limit": 5, "select": {"fields": ["id", "name"]}}))
finally:
    request("/lock", {})
```

会话仅能操作一个库。隐藏只控制列表展示。显式追加 ?reveal=true 可列出或打开隐藏库。此版本面向受信任的本机客户端，X-Kollection-Client 是自报标识，尚无插件独立授权、远程访问或进程沙箱。POST /lock 仅关闭当前会话。

## 资源和并发

| 接口 | 行为 |
|---|---|
| GET /schema | 标签、属性、库 revision、总数 total 及各标签与属性的 counts |
| GET /items?limit=50 | 默认按更新时间倒序，按 id 打破平局 |
| GET /items/{id} | 完整收藏及反向引用 incoming、引用目标名称 targets |
| POST /items | 传 name，可附直接标签 tags 和按属性 ID 索引的 values |
| PATCH /items/{id} | 传对象 revision 及局部更改。省略的字段保持不变，tags 整组替换，失去归属的值自动清理 |
| DELETE /items/{id} | X-Revision 填对象 revision。永久删除，被引用则拒绝 |
| /tags、/properties | GET 列表或单个，POST 创建，PATCH 改名，DELETE 删除。写入的 X-Revision 填库 revision |

每个属性的 values 都是数组。单值最多一项。日期、布尔、数字等使用规范文本，例如 `{"text":"9.4"}`。引用用 `{"target":"目标ID","extras":["署名","分工"]}`，附加文本按定义顺序排列。PATCH 只替换提交的属性，空数组清除该属性。
所有写入返回 revision 和 results，后者按操作顺序含 type、id、可选 as 与对象 revision。失败时返回 code 和 message，400 表示输入不合法，403 表示无权访问，404 表示资源缺失，409 表示冲突、重复或仍被引用。冲突应重新读取并核对差异。

## POST /commands

每批 1 到 200 个操作，必须指定 atomic 为 true。涉及标签或属性定义时必须指定库 revision。以空库为例，以下内容一次提交，任一步失败则整体回滚。别名只在本批中有效，仅用于 ID 位置，且只能引用前面创建的对象。

```json
{
  "atomic": true,
  "revision": 0,
  "operations": [
    {"op":"tag.create","as":"work","tag":{"name":"作品"}},
    {"op":"property.create","as":"author","property":{"owner":"$work","name":"作者","kind":"reference","mode":"list","extras":["署名"]}},
    {"op":"item.create","as":"person","name":"青川"},
    {"op":"item.create","name":"雨后","tags":["$work"],"values":{"$author":[{"target":"$person","extras":["山川"]}]}}
  ]
}
```

## POST /query

将以下字段中的示例 ID 替换为 GET /schema 返回的实际 ID。

```json
{
  "where":{"and":[{"tag":"作品ID","includeChildren":true},{"search":"山川"}]},
  "select":{"fields":["id","name"],"properties":["作者属性ID"]},
  "expand":[{"property":"作者属性ID","fields":["id","name"],"extras":true}],
  "orderBy":[{"field":"name","direction":"asc"}],
  "limit":50
}
```

- where 每个节点只允许一个逻辑条件或叶子条件。支持 and、or、not，深度至多 8，共 64 个节点。支持 tag、untagged、search、references（谁引用了这个 ID）、referencedBy（这个 ID 引用了谁）。
- 属性条件格式为 `{"property":"属性ID","op":"between","value":[4,8]}`。eq、ne、in、notIn、containsAny、containsAll 用于成员判断，ne 与 notIn 对未填写也成立。gt、gte、lt、lte、between 适用于数字和日期。between 含上下界，要求同一元素同时满足。exists、isEmpty 不传 value。文本支持 startsWith、endsWith，contains 对多值按成员匹配、对单值文本按子串匹配。
- select 省略时返回完整条目。expand 只展开一层，结果在 expanded 中，每个属性对应数组。orderBy 可按 name、id、updatedAt、createdAt 或单值非引用属性排序。limit 默认 50，最大 200。下一页原样提交条件并附 cursor，取自上页 nextCursor。库变化后游标失效，需要重新查询第一页。
- 部分关键词搜索、属性排序和计数仍可能遍历大量记录。此版未提供任意 SQL 执行、全文索引和跨库查询。

## GET /events

使用支持自定义请求头的流式 HTTP 客户端。ready 提供当前 revision。每次事务成功后收到一条 commit，含 revision、source、changes，变更仅给出操作结果，不传属性值。标签级联变化应重新读取相关资源。heartbeat 不延长会话。流关闭后重新连接并对比 revision，有缺口则重新查询。当前无事件持久化和重放。
