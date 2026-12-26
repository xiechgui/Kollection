"""No network or site API is needed for this demo."""
def run(ctx, item):
    ctx.update(fields=[dict(name="示例来源", kind="文本", value="模拟清单")])
    for i in range(1, 3):
        key = dict(site="example", kind="work", key=str(i))
        if not ctx.find(identity=key)["exists"]:
            ctx.create(f"https://example.org/works/{i}", f"示例作品 {i}",
                       tags=["作品"], identities=[key], role="所属系列")
        ctx.progress(i, 2)
