#!/usr/bin/env python3
"""Check the built website in site/public. `make site` runs it. Exit 1 on any problem.

- A link or asset on this site exists, under the path that GitHub Pages serves it from, and a
  #fragment names an element on the page.
- A link to a file in this repository names a file that exists.
- No `src`, `href`, or CSS `url()` loads a script, style, font, or image from another host.
- Every diagram has a text description.
"""
import json
import os
import re
import sys
from html.parser import HTMLParser
from urllib.parse import unquote, urljoin, urlsplit

ROOT = "site/public"
BASE = "https://cychiang.github.io/xp-provider-gen/"
REPO = "https://github.com/cychiang/xp-provider-gen/"
LOADED = {("script", "src"), ("img", "src"), ("link", "href"), ("iframe", "src"), ("source", "src")}
NOT_LOADED = {"canonical", "alternate"}  # <link rel> values that only name a page


class Page(HTMLParser):
    def __init__(self):
        super().__init__()
        self.ids, self.refs, self.diagrams = set(), [], []
        self.in_diagram = self.in_plugin = False

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if a.get("id"):
            self.ids.add(a["id"])
        for name in ("href", "src"):
            if a.get(name):
                loaded = (tag, name) in LOADED and a.get("rel") not in NOT_LOADED
                self.refs.append((a[name], loaded))
        if a.get("data-offline-search-index-json-src"):
            self.refs.append((a["data-offline-search-index-json-src"], True))
        if a.get("data-docsy-plugin"):
            self.in_plugin = True
        if tag == "pre" and "mermaid" in (a.get("class") or "").split():
            self.in_diagram = True
            self.diagrams.append("")

    def handle_data(self, data):
        if self.in_diagram:
            self.diagrams[-1] += data
        if self.in_plugin:  # the settings of the Mermaid loader name its script
            self.refs.append((json.loads(data)["url"], True))

    def handle_endtag(self, tag):
        if tag == "pre":
            self.in_diagram = False
        if tag == "script":
            self.in_plugin = False


def output_file(path):
    f = os.path.join(ROOT, unquote(path))
    return os.path.join(f, "index.html") if path == "" or path.endswith("/") else f


def check(url, ref, loaded, pages):
    target = urljoin(url, ref)
    if target.startswith(REPO + "blob/main/") or target.startswith(REPO + "edit/main/"):
        path = urlsplit(target[len(REPO):]).path.split("/", 2)[2]
        return None if os.path.exists(path) else "no such file in the repository"
    if not target.startswith(BASE):
        if target.startswith("https://cychiang.github.io/"):
            return "outside the path that the site is served from"
        return "loads from another host" if loaded else None
    parts = urlsplit(target[len(BASE):])
    f = output_file(parts.path)
    if not os.path.isfile(f):
        return "no such page or file"
    if parts.fragment and f in pages and unquote(parts.fragment) not in pages[f].ids:
        return "no such anchor"
    return None


def main():
    pages = {}
    for folder, _, names in os.walk(ROOT):
        for name in names:
            if name.endswith(".html"):
                f = os.path.join(folder, name)
                pages[f] = Page()
                with open(f, encoding="utf-8") as fh:
                    pages[f].feed(fh.read())
    if not pages:
        sys.exit(f"{ROOT} has no pages; run make site")

    problems = set()
    for f, page in pages.items():
        url = BASE + os.path.relpath(f, ROOT).removesuffix("index.html")
        for ref, loaded in page.refs:
            reason = check(url, ref, loaded, pages)
            if reason:
                problems.add(f"{f}: {ref} ({reason})")
        for diagram in page.diagrams:
            if "accDescr" not in diagram:
                problems.add(f"{f}: a diagram has no accDescr line: {diagram.strip()[:60]!r}")

    for folder, _, names in os.walk(ROOT):
        for name in names:
            if name.endswith(".css"):
                f = os.path.join(folder, name)
                with open(f, encoding="utf-8") as fh:
                    for ref in re.findall(r"url\(([^)]+)\)", fh.read()):
                        ref = ref.strip("'\"")
                        if not ref.startswith(("data:", "#")):
                            reason = check(BASE + os.path.relpath(f, ROOT), ref, True, pages)
                            if reason:
                                problems.add(f"{f}: {ref} ({reason})")

    print("\n".join(sorted(problems)) or f"{len(pages)} pages, no broken links")
    sys.exit(bool(problems))


if __name__ == "__main__":
    main()
