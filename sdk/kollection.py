"""Kollection Python SDK. Requires Python 3.9+ and only the standard library."""
import json
from copy import deepcopy
from dataclasses import dataclass
from datetime import date, datetime
from typing import Tuple
from urllib.error import HTTPError
from urllib.parse import quote, urlsplit, urlencode
from urllib.request import HTTPRedirectHandler, ProxyHandler, Request, build_opener

__version__ = "1.0.0-alpha.14"
_host = {}


class APIError(Exception):
    """A non-success API response, without request headers or payload."""

    def __init__(self, status, code, message):
        super().__init__(f"{status} {code}: {message}")
        self.status = status
        self.code = code
        self.message = message


class Conflict(APIError):
    """Refresh the resource and reconcile the edit before retrying."""


class AccessDenied(APIError):
    """The credential lacks the scope or its session has ended."""


class MappingError(ValueError):
    """A requested alias is not mapped or has an incompatible value."""


class _LocalOnly(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def log(message):
    """Send one structured log record to the plugin manager."""
    print(json.dumps({"message": str(message)}, ensure_ascii=False), flush=True)


@dataclass(frozen=True)
class Reference:
    target: str
    extras: Tuple[str, ...] = ()

    def __post_init__(self):
        if not isinstance(self.target, str) or not self.target:
            raise MappingError("Expected a target ID")
        if not isinstance(self.extras, (tuple, list)) or not all(isinstance(x, str) for x in self.extras):
            raise MappingError("Expected a list of credit strings")
        object.__setattr__(self, "extras", tuple(self.extras))


def _id(value):
    if not isinstance(value, str) or not value.isascii() or not value.isalnum():
        raise ValueError("Invalid resource ID")
    return quote(value, safe="")


class Client:
    """Client() in a managed plugin, Client(api, token) in an external script."""

    def __init__(self, api=None, token=None, *, timeout=15):
        managed = api is None and token is None
        if managed:
            api, token = _host.get("api"), _host.get("token")
        if not api or not token:
            raise ValueError("Supply both a local API URL and a plugin token")
        u = urlsplit(api)
        if (u.scheme != "http" or u.hostname != "127.0.0.1" or not u.port or
                u.username is not None or u.password is not None or u.query or u.fragment or
                u.path.rstrip("/") != "/api/v1"):
            raise ValueError("Use the local http://127.0.0.1:PORT/api/v1 address")
        self.api = f"http://127.0.0.1:{u.port}/api/v1"
        self._token = token
        self.timeout = timeout
        self._opener = build_opener(ProxyHandler({}), _LocalOnly())
        self._invocation = deepcopy(_host.get("invocation")) if managed else None
        self._settings = deepcopy(_host.get("settings", {})) if managed else {}
        self._mapping = _host.get("mapping", {}) if managed else {}
        self.permissions = tuple(_host.get("permissions", ())) if managed else None

    def capabilities(self, *, id=None, input=None, output=None, host=None):
        """List permitted providers. A matching provider may be busy."""
        params = {"id": id, "input": input, "output": output, "host": host}
        query = urlencode({k: v for k, v in params.items() if v is not None})
        return self._request("GET", "capabilities" + ("?" + query if query else ""))

    def invocation(self):
        """Current one-shot request, or None on ordinary startup."""
        return deepcopy(self._invocation)

    def respond(self, result):
        """Submit a JSON object, published only on successful exit."""
        if not self._invocation or not isinstance(result, dict):
            raise ValueError("Expected an active call and a result object")
        return self._request("POST", "capabilities/result", result)

    def invoke(self, provider, value=""):
        """Start an approved provider and return its task ID."""
        body = {key: provider[key] for key in ("plugin", "id", "fingerprint", "approval")}
        body["value"] = value
        return self._request("POST", "capabilities/invoke", body)["id"]

    def invocation_status(self, task_id):
        return self._request("GET", "capabilities/" + _id(task_id))

    def call(self, provider, value="", *, timeout=125):
        """Wait for the result. A client-side timeout only stops polling."""
        import time
        task_id = self.invoke(provider, value)
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            row = self.invocation_status(task_id)
            if row["status"] == "completed":
                return row["result"]
            if row["status"] not in ("running", "pausing", "paused", "review"):
                raise RuntimeError("Provider " + row["status"])
            time.sleep(0.25)
        raise TimeoutError("Timed out waiting for " + task_id)

    def settings(self):
        """Copy the validated launch snapshot. External clients receive {}."""
        return deepcopy(self._settings)

    def _open(self, method, path, data=None, revision=None, timeout=None, filename=None):
        headers = {"Authorization": "Bearer " + self._token}
        if revision is not None:
            headers["X-Revision"] = str(revision)
        body = None
        if filename is not None:
            if not isinstance(data, bytes) or not 0 < len(data) <= 16 * 1024 * 1024:
                raise ValueError("Expected 1 byte to 16 MiB of attachment data")
            headers["X-File-Name"] = quote(filename, safe="")
            headers["Content-Type"] = "application/octet-stream"
            body = data
        elif data is not None:
            body = json.dumps(data, allow_nan=False, ensure_ascii=False).encode()
            headers["Content-Type"] = "application/json"
        req = Request(self.api + "/" + path, data=body, headers=headers, method=method)
        try:
            return self._opener.open(req, timeout=timeout or self.timeout)
        except HTTPError as exc:
            with exc:
                try:
                    result = json.load(exc)
                except ValueError:
                    result = {}
            error = {403: AccessDenied, 409: Conflict}.get(exc.code, APIError)
            raise error(exc.code, result.get("code", "http"), result.get("message", "Request failed")) from None

    def _request(self, *args, **kwargs):
        with self._open(*args, **kwargs) as r:
            return json.load(r)

    def schema(self):
        return self._request("GET", "schema")

    def get(self, item_id):
        return self._request("GET", "items/" + _id(item_id))

    def query(self, **options):
        """One page. Pass where, select, expand, orderBy, limit and cursor as needed."""
        return self._request("POST", "query", options)

    def items(self, **options):
        """Iterate all matching pages. A changed library raises Conflict."""
        while True:
            page = self.query(**options)
            yield from page["items"]
            if not page.get("nextCursor"):
                break
            options["cursor"] = page["nextCursor"]

    def create(self, name, *, tags=(), values=None):
        request = {"name": name, "tags": list(tags), "values": values or {}}
        return self._request("POST", "items", request)["results"][0]

    def update(self, item_id, revision, *, name=None, tags=None, values=None):
        data = {"revision": revision}
        for key, value in (("name", name), ("tags", tags), ("values", values)):
            if value is not None:
                data[key] = value
        return self._request("PATCH", "items/" + _id(item_id), data)["results"][0]

    def delete(self, item_id, revision):
        return self._request("DELETE", "items/" + _id(item_id), revision=revision)

    def commands(self, operations, *, revision=None):
        """Submit one atomic batch. Schema changes require a library revision."""
        data = {"atomic": True, "operations": list(operations)}
        if revision is not None:
            data["revision"] = revision
        return self._request("POST", "commands", data)

    def events(self):
        """Yield ready/commit events. Close the iterator to release its connection."""
        with self._open("GET", "events", timeout=max(self.timeout, 45)) as stream:
            kind = ""
            for line in stream:
                if line.startswith(b"event: "):
                    kind = line[7:].decode().strip()
                if line.startswith(b"data: ") and kind in ("ready", "commit"):
                    yield kind, json.loads(line[6:])

    def resources(self, item_id):
        return self._request("GET", "resources/" + _id(item_id))

    def link(self, item_id, revision, kind, locator, name=""):
        data = {"kind": kind, "locator": locator, "name": name}
        return self._request("POST", "resources/" + _id(item_id), data, revision)["results"][0]

    def attach(self, item_id, revision, filename, content):
        return self._request("PUT", "resources/" + _id(item_id), content, revision,
                             filename=filename)["results"][0]

    def preview(self, item_id, revision, content):
        path = "resources/" + _id(item_id) + "/preview"
        if content is None:
            return self._request("DELETE", path, revision=revision)
        return self._request("PUT", path, content, revision, filename="preview.jpg")

    def content(self, resource_id):
        with self._open("GET", "resources/" + _id(resource_id) + "/content") as r:
            return r.read()

    def edit_resource(self, item_id, revision, resource_id, **changes):
        path = "resources/" + _id(item_id) + "/" + _id(resource_id)
        return self._request("PATCH", path, changes, revision)["results"][0]

    def remove_resource(self, item_id, revision, resource_id):
        path = "resources/" + _id(item_id) + "/" + _id(resource_id)
        return self._request("DELETE", path, revision=revision)["results"][0]

    def progress(self, done=0, total=0, message=""):
        """Report a safe checkpoint. Wait here if the owner requested a pause."""
        import time
        data = {"done": done, "total": total, "message": message}
        while self._request("POST", "tasks/progress", data)["paused"]:
            time.sleep(0.5)

    def binding(self, key):
        if key not in self._mapping:
            raise MappingError(f"No managed binding for {key!r}")
        return Binding(self, self._mapping[key])


class Binding:
    """A particular mapped tag and its direct or inherited fields."""

    def __init__(self, client, mapping):
        self.client = client
        self.tag = mapping["tag"]
        self._fields = mapping.get("fields") or {}

    def has(self, key):
        return key in self._fields

    def _field(self, key):
        if not self.has(key):
            raise MappingError(f"Unmapped field: {key}")
        return self._fields[key]

    def field(self, key):
        return self._field(key)["id"]

    def items(self, *, where=None, **options):
        tag = {"tag": self.tag, "includeChildren": True}
        return self.client.items(where={"and": [tag, where]} if where else tag, **options)

    def read(self, item, key):
        """Decode one field from a full item. Missing single values return None."""
        field = self._field(key)
        result = []
        for value in item.get("values", {}).get(field["id"], []):
            kind = field["kind"]
            if kind == "reference":
                result.append(Reference(value["target"], value.get("extras") or ()))
            else:
                text = value["text"]
                decode = {"boolean": lambda x: x == "true", "integer": int,
                          "decimal": float, "datetime": lambda x: datetime.fromisoformat(x[:26] + "+00:00"), "date": date.fromisoformat}.get(kind, str)
                result.append(decode(text))
        if field["mode"] == "single":
            return result[0] if result else None
        return result

    @staticmethod
    def _encode(kind, value):
        if kind == "reference":
            if not isinstance(value, Reference):
                raise MappingError("Expected Reference(target, extras)")
            return {"target": value.target, "extras": list(value.extras)}
        if kind == "boolean" and type(value) is bool:
            return {"text": "true" if value else "false"}
        if kind == "integer" and type(value) is int:
            return {"text": str(value)}
        if kind == "decimal" and type(value) in (float, int):
            return {"text": json.dumps(value, allow_nan=False)}
        if kind == "datetime" and type(value) is datetime:
            if value.tzinfo is None:
                raise MappingError("Timezone required")
            return {"text": value.isoformat()}
        if kind == "date" and type(value) is date:
            return {"text": value.isoformat()}
        if kind in ("text", "long", "url", "enum", "date", "datetime") and isinstance(value, str):
            return {"text": value}
        raise MappingError(f"Invalid value for {kind}")

    def values(self, fields):
        """Encode mapped input for a create, patch or atomic command."""
        result = {}
        for key, value in fields.items():
            field = self._field(key)
            if value is None:
                rows = []
            elif field["mode"] == "single":
                rows = [value]
            elif isinstance(value, (list, tuple)):
                rows = value
            else:
                raise MappingError(f"{key} expects a list")
            result[field["id"]] = [self._encode(field["kind"], x) for x in rows]
        return result

    def create(self, name, /, **fields):
        return self.client.create(name, tags=[self.tag], values=self.values(fields))

    def update(self, item, /, **fields):
        return self.client.update(item["id"], item["revision"], values=self.values(fields))
