# Kollection 本机 API · 1.0.0-alpha.16

管理页「插件管理 → 访问凭证」显示当前服务地址。以下路径均相对于 /api/v1。[OpenAPI 3.1](openapi.json) 也可通过 GET /openapi.json 获取。

## Python SDK

[下载源码](sdk/kollection.py) 或从本机 GET /sdk/kollection.py 获取同版本模块。Python 3.9+，仅用标准库。外部脚本与 kollection.py 放在一起，使用 `Client(api, token)`，api 填管理页显示的完整本机 API 根地址。托管脚本直接使用 `Client()`，由运行器注入模块、单库凭证和已确认的字段映射。

- `client.items(**options)` 按 /query 条件翻页，`query` 只获取一页。`get(id)`、`create(name, tags=..., values=...)`、`update(id, revision, ...)`、`delete(id, revision)` 操作条目。`commands(operations, revision=...)` 执行原子批次。`events()` 逐条产生 (事件名, 数据)。发生版本冲突时请先重新读取并确认变更。
- 需要映射时，在 plugin.json 声明 bindings，参见 [字段完整度清单](examples/field-check/plugin.json) 和 [示例入口](examples/field-check/main.py)。每组包含 key、label、fields，最多 16 组，每组最多 64 个字段。key 使用小写英文字母开头，后接小写字母、数字或下划线，最长 48 个字符。constructor 和 prototype 保留。
- 每组必选一个标签。只需要标签时将 fields 设为 []。字段声明 key、label、kind、mode，required 默认 false。引用可用 target 指向另一组 key。可选择本标签及祖先的属性，类型和单值、列表、集合模式须完全一致。同组不能重复选择同一属性。引用目标组须满足引用的标签限制。
- 安装和复核时随 permissions 提交 `"mapping":{"record":{"tag":"标签ID","fields":{"description":"属性ID"}}}`。可选字段未选择时省略。启动和重载时提交已保存的配置。改名保留绑定，删除已选属性或标签后需重新配置。插件页的 installed.needsMapping 标记失效配置。
- 映射不授予或缩减 API 权限。查询需要 item.read，写入需要相应的创建或更新权限。脚本仍以本机用户身份运行。

```python
from kollection import Client, log

record = Client().binding("record")
count = sum(record.read(item, "description") is not None for item in record.items())
log(f"已填文本 {count} 条")
```

可选字段先用 `record.has("released")` 判断是否已映射。`record.items()` 包含子标签。需要写入时，`record.create("示例", description="文本")` 自动附加映射标签。创建时将收藏名称作为第一个位置参数传入，更新时第一个位置参数是完整条目。这样即使插件声明了 name 或 item 字段，也可以正常传递。`record.update(item, description=None)` 清空已选属性。日期使用 datetime.date，引用使用 Reference(目标ID, 附加值列表)，多值传列表。`record.values({...})` 可构造批次需要的 values。

## 外部脚本

在当前库创建只读凭证，选择 item.read。使用 Authorization 请求头发送，避免写入代码、URL 或日志。以下示例只访问本机，不经过代理。

```python
import json
from getpass import getpass
from urllib.request import build_opener, ProxyHandler, Request

root = "http://127.0.0.1:5279/api/v1"
headers = {"Authorization": "Bearer " + getpass("Token: ")}
client = build_opener(ProxyHandler({}))
with client.open(Request(root + "/items?limit=5", headers=headers), timeout=10) as r:
    print(json.load(r)["total"])
```

## 访问边界

- 桌面启动密钥 X-Desktop-Key 用于 /libraries 及其子路径。浏览器从本次程序启动链接取得该密钥。库会话 X-Session 可管理本库插件及授权。X-Kollection-Client 仅作标识。
- 插件 Bearer 令牌绑定单个库和授权会话。禁止管理收藏库、授权、插件或锁定会话。每次启用或重新加载都更换运行凭证。退出、停用、撤销和授权会话失效时关闭授权及事件连接。插件请求不会给会话续期。
- GET /credentials 列出外部凭证。POST /credentials 传 name 和 permissions，返回 credential 及只展示一次的 token。DELETE /credentials/{id} 立即撤销。仅存内存。
- item.read 可获取库内所有收藏及引用、搜索和展开。item.create、item.update、item.delete 各自对应新增、修改、删除。修改可以清除属性值及移除标签。schema.read 可读取标签、属性和计数。schema.write 可创建或重命名。schema.delete 能级联清除数据。events.subscribe 可接收当前库的变更类型和对象 ID。批量提交逐项预检，任意一项越权则整批拒绝。
- 这版没有标签或字段级别的访问过滤。事件与 API 授权不能隔离本机系统访问，Python 脚本必须可信。

## 本地 Python 运行器

查看 [plugin.json](examples/library-count/plugin.json) 和 [main.py](examples/library-count/main.py)。插件 ID 以 plugin.json 中的 id 为准。只查找插件目录下的第一层和第二层文件夹。找到清单后停止向下查找。遇到重复 ID 时暂停加载该 ID 的所有候选包，已授权的记录保留。移动目录后须保持清单、脚本、工具和设置声明的内容不变才能复用授权。插件 ID 不保留，候选包完全来自插件目录。清单和代码使用 UTF-8，分别不超过 16 KiB、512 KiB。仅加载单文件入口。运行器使用 Python 隔离模式，从已审核的内存副本执行。入口可直接访问 kollection 字典的 api、id、token、permissions 字段。

GET /plugins 重新扫描目录并返回候选包、安装记录和运行状态。POST /plugins/{id}/install 使用 fingerprint 和 permissions 子集安装。approve 还需携带已安装的 previous 指纹，批准后停用旧进程。start、reload 使用当前指纹和已批准权限。stop 传空对象，uninstall 传 previous。GET /plugins/{id}/logs 返回按时间正序排列的日志。清单或代码内容变化后，启动前需要重新批准。现有进程仅执行启动时读取的版本。

使用 print(json.dumps({"message":"同步完成"}), flush=True) 输出单行日志。每秒最多 10 条，每行最多 4096 字节，展示前 400 字符，内存保留每个插件最近 100 条。请勿输出敏感数据。单库最多同时运行 8 个托管插件、合计 64 个有效凭证。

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

## 任务中心

每次托管启动生成独立任务。当前库的 X-Session 可 GET /tasks，或 POST /tasks/{id}/pause、resume、cancel、retry。取消会结束进程、撤销凭证，已提交的数据保留。失败、中断或取消后可以从头重试，代码、映射和授权须保持一致。重试使用新 ID 和新凭证，retryOf 指向原任务。插件应自行实现查重或幂等写入。

仅托管进程可以 POST /tasks/progress，上报 done、total（0 为总数未知）与 message（不超过 160 字）。在循环的安全边界调用 `client.progress(done, total, "处理中")`，SDK 收到 paused 后原地等待并每 0.5 秒检查一次。暂停请求尚未到达检查点时显示等待暂停。任务信息会保存在库中，请勿上报密码、令牌或敏感路径。

## 收藏资源

- resource.read 允许 GET /resources/{item} 获取列表、GET /resources/{resource}/content 下载附件，或 POST /resources/covers 传入 {"items":["收藏ID"]} 获取最多 50 项的 JPEG 缩略图（按收藏 ID 索引的 Base64）。未设置封面的项目省略。
- resource.write 允许 POST /resources/{item} 提交 {"kind":"web","locator":"https://example.org","name":"主页"} 或 kind=local 的绝对路径。PUT 同一路径上传非空附件，正文为二进制，X-File-Name 使用 UTF-8 百分号编码，最大 16 MiB。PATCH /resources/{item}/{id} 提交 name 或 cover。只有能生成缩略图的库内图片可设置封面。
- resource.delete 允许 DELETE /resources/{item}/{id}。插件删除有资源的收藏同时要求 item.delete 和 resource.delete，原子批次也执行该检查。地址引用不会被服务端打开或下载。
- 写入均须将收藏版本传入 X-Revision。成功时 results[0] 包含 id（收藏）、resource（资源）和 revision（收藏新版本）。过期写入返回 409。变更通过 /events 发送。Python SDK 提供 resources、link、attach、content、edit_resource、remove_resource。

```python
item = client.get(item_id)
file = client.attach(item_id, item["revision"], "notes.txt", b"sample")
assert client.content(file["resource"]) == b"sample"
```

## 文件导入和视图

- fileImport.kind=index 声明文件索引，只映射 file。kind=media 声明元信息提取，依次映射 file 和 media，后者必须为前者的子孙标签。多个插件共用同一套 file 属性映射。references 为可选的作品引用建议，建标签及字段须由用户确认。
- 声明 tools 时，最多列出 8 个同目录的 EXE 文件名，每个最多 128 MiB。清单、入口脚本和所列工具的内容共同决定包指纹，工具缺失时包不可用。扫描入口通过 kollection["tools"] 取得插件目录。发布脚本已将 sdk/file_import.py 合入两个导入包的 main.py。
- file-index 使用 path、recursive、auto、startup、mode 和 interval 等设置。安装时可选 autoStart=true。已授权的库会话可在 start 时发送 plan=true，依次载入当前库中勾选 startup 的有效配置，每个配置保留自己的扫描范围、筛选和确认策略。普通启动使用选定配置及临时参数。
- 文件指纹是大写十六进制字节长度。同长度时按需追加冒号及完整大写 SHA-256。路径、修改时间和文件标识仅用于复查缓存。仅相同完整指纹允许自动合并。文件对象 ID 保持稳定。locations、pending 为有序 JSON 字符串列表，包含路径状态和待处理选择，属于当前库。手动处理在后续扫描中复核。
- image-import、video-import 按已索引路径提取元信息并更新原对象，不建新对象。refresh=true 可强制重新提取。
- GET /preferences/disks 和 POST /preferences/disks 读取或替换当前库的卷别名。POST /files/open 接收 id 和 path，只允许打开已登记、正常的本地常见媒体或文档。两者均限桌面库会话。
- 托管进程可以在 POST /tasks/progress 中提交 review=true，循环等待 paused=false。任务状态 review 时由库会话 POST /tasks/{id}/confirm 确认当前批次，也可以取消。重试沿用原路径与选项，再次扫描和确认。
- 属性定义的 readOnly 控制网页编辑，API 权限仍由凭证决定。datetime 属性使用带时区的 RFC 3339 字符串，写入时统一到 UTC。引用属性的 cover=true 允许来源对象取引用目标的缩略图。手动附件封面优先，其次为对象自身缓存，最后为一层引用，按属性创建顺序和引用顺序取第一张可用图。
- resource.write 可 PUT /resources/{item}/preview，传 X-Revision、X-File-Name 和非空图片字节，DELETE 同一路径并传 X-Revision 可清除缓存。缓存不修改收藏版本。SDK 使用 client.preview(item_id, revision, bytes_or_none)。
- 查询条件 {"unreferenced":true} 匹配没有其他对象引用的对象。GET /preferences/view 和 POST /preferences/view 仅限桌面库会话，view 为空串时显示全部对象，标签 ID 含后代。- 表示无标签，@free、@lost、@duplicates、@pending、@offline 为文件视图。

## 插件配置（Alpha.12）

插件目录可放置 settings.json，与脚本一起参与指纹校验。声明大小上限 64 KiB，最多 12 组、共 64 个字段。字段 key 在插件内唯一，以小写英文字母开头，后续可用英文字母、数字、下划线，总长不超过 48。可用 text、path（本机绝对路径）、boolean、integer、enum、password。枚举使用 options 字符串数组。密钥无默认值。

```json
{"version":1,"groups":[{"name":"任务","fields":[
  {"key":"limit","type":"integer","label":"批量上限","min":1,"max":500,"default":50},
  {"key":"accessKey","type":"password","label":"访问密钥"}
]}]}
```

- GET /plugins 的 available.settings 返回声明。只有当前库会话能管理配置。GET /plugins/{id}/profiles 列出 id、name、revision、values、configured（已配置密钥名）及 outdated。声明文件字节变化时旧配置只可删除。每插件每库最多 64 份。
- POST /plugins/{id}/profiles 新建使用 {"op":"save","fingerprint":"…","name":"常用","values":{"limit":20}}。更新另传 id 和 revision，全量替换普通字段，密钥省略保留，null 清除。删除传 op=delete、fingerprint、id、revision。保存返回 id 和 revision。过期操作返回 409。
- POST /plugins/{id}/start 和 reload 除授权参数外可传 profile（配置 ID）、profileRevision、stepOverrides、overrides。按默认值、配置、步骤、本次参数的顺序逐层覆盖，仅后两层不接受密钥。配置内的密钥使用当前 Windows 用户的 DPAPI 保护，启动时经标准输入传入。SDK 的 client.settings() 返回快照副本。外部客户端得到空字典。索引插件由宿主根据设置生成任务信息，调用方无需传 scan。
- 任务只记录配置引用、非密钥覆盖和扫描参数。重试检查配置版本。宿主屏蔽结构化日志和进度中的原样密钥，插件仍须避免在输出和收藏中写入敏感信息。卸载保留配置。

## 单次能力调用（Alpha.13）

在独立插件的 plugin.json 中可加入以下声明。一个插件最多声明 16 项，id 在包内唯一，output 为稳定的结果类型标识。文件扫描插件使用原有的审核任务流程。

```json
{"capabilities":[{"id":"catalog.search","name":"搜索收藏","input":"text","output":"items"}]}
```

- input 支持 none、text、item（收藏 ID）与 url。仅 url 可以声明 hosts 数组，匹配给定主机和子域名。宿主不主动访问网址。输入为字符串，至多 8192 字节。
- GET /capabilities 可按 id、input、output、host 筛选。只返回当前库已安装、指纹和映射有效的提供方。busy 为 true 时不自动终止原进程。同一能力可由多个插件提供，调用方选择具体插件。
- POST /capabilities/invoke 提交选中提供方返回的 plugin、id、fingerprint、approval，以及 value，返回任务 id。桌面会话可另传与 start 相同的配置和覆盖参数。若插件文件、映射或授权变化需重新获取提供方。
- GET /capabilities/{id} 返回 status、output、result。只有创建调用的凭证及库会话可查。脚本使用 client.invocation() 区分请求和普通启动，使用 client.respond(dict) 向 POST /capabilities/result 提交一次 JSON 对象，序列化后不超过 32 KiB，嵌套不超过 12 层。提交后正常退出才发布结果。未提交结果、异常退出或超过 120 秒均视为失败。取消、锁库和撤销调用凭证会终止未完成调用。
- 任务记录保留最近 100 条，含返回数据。宿主不把原输入保存到任务记录，不支持自动重放。插件不要把输入中的敏感内容复制到日志、结果或进度中。
- 桌面安装或复核时显式传 shared=true 才允许其他客户端调用该插件。Bearer 调用方需 capability.read 发现、capability.invoke 执行和读取结果，且持有提供方已授权的所有权限。调用只用默认设置，不允许指定其他配置或覆盖。受委托的单次调用不能继续嵌套。共享允许启动本地代码，API 权限无法隔离脚本对操作系统的访问。

```python
from kollection import Client
client = Client()
providers = client.capabilities(id="catalog.search", input="text")
provider = next(p for p in providers if p["plugin"] == "library-count" and not p["busy"])
result = client.call(provider, "示例")
```

异步调用使用 client.invoke(provider, value) 和 client.invocation_status(task_id)。调用方脚本应等子任务结束再退出。完整提供方示例见 examples/library-count 和 examples/field-check。

## 工作流（Alpha.14）

仅当前库的桌面会话可管理工作流。插件及外部凭证不能创建、读取和执行工作流。

- GET /workflows 列出当前库的定义。POST /workflows 传 name 与 steps 新建，编辑时附上 id 和 revision。名称唯一，定义不超过 128 KiB，支持 1 至 16 步。
- 步骤使用唯一 key，引用只能指向前面的步骤。plugin、fingerprint、approval 取自 GET /capabilities，capability 取其 id。可传 profile、profileRevision、stepOverrides，密钥只能由已有配置提供。声明 confirm=true 会在执行此步前暂停并等待确认。
- input.source 可为 none、run、fixed 或之前步骤的 key。fixed 配合 value，引用结果时使用 field 指定对象字段或数组下标，例如 items.0.name。仅字符串、布尔值及数字可作为后续输入。引用缺失会停止执行。
- 可选的 when 使用 source、field、op、value。支持 exists、missing、eq、ne、gt、lt。不存在的值仅匹配 missing，空数组存在。条件不成立时跳过此步，不产生输出。不会执行用户脚本表达式。
- POST /workflows/{id}/run 传 revision 和可选的 value，返回工作流父任务。每库同时执行一条。GET /tasks 返回父任务的 workflow 和 trace。trace 含步骤状态和子任务 ID，输出在子任务 result 中。运行输入不直接记录，固定值、普通步骤配置、插件输出会保存在库中。
- 发起会话可通过 POST /tasks/{id}/pause、resume、confirm、cancel 控制父任务。暂停在当前步骤完成后生效，取消将终止当前子进程。失败立即停止。锁库会取消，意外退出后不重放。已写入的变更不会回滚。
- POST /workflows/{id}/delete 传 revision 删除定义，保留任务历史。工作流更新只影响下一次运行。插件文件、授权、绑定或配置版本变化后需复核。

## Alpha 17 文件索引修复

- 自动启动任务的 scan.profiles 保存按执行顺序排列的配置 ID 和 revision。重试要求列表非空，且与当前启用的配置逐项相同。历史快照缺失、配置增删或版本变化返回 409，请重新核对后启动。
- POST /plugins/{id}/approve 可选 repair 字段为插件 ID 数组。只允许同步同一文件标签、原文件映射相同且已失效的插件。所有映射一起校验和提交，保留其他插件的媒体属性、授权、程序指纹及配置。不提供 repair 时逐个复核，已有有效映射仍须一致。
- 文件索引器只在出现新副本准备合并时复核已缓存的候选内容。同一路径的明确处理不会关联其他不可校验的旧文件。跨对象转移以关联路径分组提交，超过单事务限制时终止并提示缩小范围。扫描根不可访问、身份变更或目录枚举失败时停止提交。

## Alpha 18 · 文件与会话

- GET /plugins/status 仅返回运行中的插件 ID。GET /plugins 重新读取完整清单与指纹。POST /activity 由桌面交互触发续期，X-Idle-Until 为服务器到期时间的 Unix 毫秒数。任务与插件轮询不续期。
- POST /query 的 stream=true 按 ID 顺序读取，total 为 -1，禁止自定义排序。默认游标绑定库版本。live=true 允许写入期间继续向后读取，可能漏掉游标之前的新增对象，适合下一轮可补齐的元信息提取。
- POST /files/page 限桌面会话，接受 tag、tab（queue、copies、disks）、term、summary、after 和 revision。首次传 summary=true 取得统计，后续传上一页的 next 作为 after。最多 50 项。
- 批量启动的索引插件通过 tasks/progress 提交 plan（从 1 开始）、state 与 message。桌面通过 POST /tasks/{id}/confirm-plan 和 plan 序号确认。重新扫描后变更内容不同会再次要求确认。
