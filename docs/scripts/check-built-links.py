"""Validate local HTML links, IDs and generated machine-readable index in the built site."""
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import urljoin, urlsplit, unquote
import os, re, sys
dist=Path(__file__).resolve().parents[1]/".vitepress/dist"
base="/"+os.getenv("DOCS_BASE","/watchpost/").strip("/")+"/"
if base=="//": base="/"
class Page(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True); self.ids=set(); self.links=[]
    def handle_starttag(self,tag,attrs):
        a=dict(attrs)
        if a.get("id"): self.ids.add(a["id"])
        if tag in ("a","img","script","link"):
            link=a.get("href" if tag in ("a","link") else "src")
            if link: self.links.append(link)
pages={}; errors=[]; checked=0
for f in dist.rglob("*.html"):
    p=Page();p.feed(f.read_text());pages[f]=p
for f,p in pages.items():
    origin="https://t4hd3r.github.io"+base+f.relative_to(dist).as_posix()
    for link in p.links:
        u=urlsplit(urljoin(origin,link))
        if u.scheme not in ("http","https") or u.netloc!="t4hd3r.github.io" or not u.path.startswith(base): continue
        target=dist/unquote(u.path[len(base):])
        if target.is_dir(): target=target/"index.html"
        elif not target.is_file() and not target.suffix: target=Path(str(target)+".html")
        if not target.is_file(): errors.append(f"{f.relative_to(dist)} -> {link}: missing target")
        elif u.fragment and target in pages and unquote(u.fragment) not in pages[target].ids: errors.append(f"{f.relative_to(dist)} -> {link}: missing anchor")
        checked+=1
idx=(dist/"llms.txt").read_text(); full=(dist/"llms-full.txt").read_text()
for u in re.findall(r"\]\((https?://[^)]+)\)",idx):
    local=dist/unquote(urlsplit(u).path[len(base):])
    if not local.is_file() or local.read_text().strip() not in full: errors.append("invalid machine source: "+u)
root=dist.parents[1]
sources=[p for p in root.rglob("*.md") if not any(x.startswith(".") or x in ("node_modules","public","scripts") for x in p.relative_to(root).parts)]
for source in sources:
    rel=source.relative_to(root)
    mirror=dist/"manual"/rel
    clean=re.sub(r"^---\r?\n[\s\S]*?\r?\n---\r?\n","",source.read_text()).strip()+"\n"
    if not mirror.is_file() or mirror.read_text()!=clean:errors.append("source mirror drift: "+str(rel))
kit=dist/"operations-kit";repo=root.parent
profiles=["claude-desktop","claude-code","cursor","antigravity","generic"]
for filename,src in [(x+".json",repo/"integrations/mcp"/(x+".json")) for x in profiles]+[("SKILL.txt",repo/"skills/watchpost-ops/SKILL.md"),("INTEGRATE.txt",repo/"skills/watchpost-integrate/SKILL.md")]:
    if not (kit/filename).is_file() or (kit/filename).read_bytes()!=src.read_bytes():errors.append("kit drift: "+filename)
if errors: print("\n".join(sorted(set(errors))),file=sys.stderr);sys.exit(1)
print(f"Verified {len(pages)} HTML pages, {checked} internal references and machine-source parity.")
