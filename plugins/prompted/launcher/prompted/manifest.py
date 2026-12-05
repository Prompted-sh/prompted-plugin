"""Reads and checks a workflow's prompted.yaml."""

import os
import re

import yaml

SCHEMA = 1
ID = re.compile(r"^[a-z0-9]+(-[a-z0-9]+)*$")


class ManifestError(Exception):
    pass


def _list_of_str(value, where):
    if not isinstance(value, list) or not value or not all(isinstance(v, str) and v for v in value):
        raise ManifestError("%s must be a list of words" % where)
    return value


def load(folder):
    """The manifest in `folder`, checked. Anything unexpected stops the install before it starts."""
    path = os.path.join(folder, "prompted.yaml")
    try:
        with open(path, encoding="utf-8") as handle:
            data = yaml.safe_load(handle)
    except FileNotFoundError:
        raise ManifestError("prompted.yaml is missing")
    except yaml.YAMLError as error:
        raise ManifestError("prompted.yaml is not valid YAML: %s" % error)
    if not isinstance(data, dict):
        raise ManifestError("prompted.yaml is empty")
    if data.get("schema") != SCHEMA:
        raise ManifestError("this installer reads manifest schema %d; update the installer" % SCHEMA)
    if not ID.match(str(data.get("id", ""))):
        raise ManifestError("id must be lowercase words joined by hyphens")
    runtime = data.get("runtime") or {}
    if not os.path.isfile(os.path.join(folder, runtime.get("pixi", ""))):
        raise ManifestError("runtime.pixi must name the pixi.toml next to prompted.yaml")
    steps = data.get("steps") or []
    seen = set()
    for step in steps:
        sid = step.get("id")
        if not ID.match(str(sid or "")) or sid in seen:
            raise ManifestError("every step needs its own id")
        seen.add(sid)
        _list_of_str(step.get("run"), "steps.%s.run" % sid)
        if step.get("in", "env") not in ("env", "system"):
            raise ManifestError("steps.%s.in must be env or system" % sid)
    for conn in data.get("connections") or []:
        for agent, how in (conn.get("agents") or {}).items():
            where = "connections.%s.agents.%s" % (conn.get("id"), agent)
            _list_of_str(how.get("add"), where + ".add")
            _list_of_str(how.get("check"), where + ".check")
    data.setdefault("expose", [])
    data.setdefault("connections", [])
    data.setdefault("first_run", {})
    data.setdefault("compat", {})
    return data
