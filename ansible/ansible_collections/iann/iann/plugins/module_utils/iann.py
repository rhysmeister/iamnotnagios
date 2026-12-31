# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)
"""Shared code for the iann.iann modules: talking to IANN's configuration
API (/api/v1/config) and users API (/api/users) with an API token."""

from __future__ import absolute_import, division, print_function

__metaclass__ = type

import json

from ansible.module_utils.basic import AnsibleModule, env_fallback
from ansible.module_utils.six.moves.urllib.parse import quote
from ansible.module_utils.urls import fetch_url

CONNECTION_ARGS = dict(
    iann_url=dict(type="str", required=True, fallback=(env_fallback, ["IANN_URL"])),
    iann_token=dict(type="str", required=True, no_log=True, fallback=(env_fallback, ["IANN_TOKEN"])),
    validate_certs=dict(type="bool", default=True),
    iann_timeout=dict(type="int", default=30),
)


class IANNError(Exception):
    def __init__(self, status, body):
        self.status = status
        self.body = body or {}
        msg = self.body.get("error") or "HTTP %s" % status
        super(IANNError, self).__init__(msg)


def clean(value):
    """Drop unset (None) options, also inside nested dicts and lists."""
    if isinstance(value, dict):
        out = {}
        for k, v in value.items():
            c = clean(v)
            if c is not None:
                out[k] = c
        return out
    if isinstance(value, list):
        return [clean(v) for v in value if v is not None]
    return value


class IANN(object):
    def __init__(self, module):
        self.module = module
        self.base = module.params["iann_url"].rstrip("/")

    def request(self, method, path, body=None, query=None):
        url = self.base + path
        if query:
            url += "?" + "&".join("%s=%s" % (k, quote(str(v))) for k, v in query.items())
        headers = {
            "Authorization": "Bearer " + self.module.params["iann_token"],
            "Accept": "application/json",
        }
        data = None
        if body is not None:
            data = json.dumps(body)
            headers["Content-Type"] = "application/json"
        resp, info = fetch_url(self.module, url, data=data, headers=headers, method=method,
                               timeout=self.module.params["iann_timeout"])
        status = info.get("status", -1)
        # On an HTTP error fetch_url has already read the body into info.
        raw = info.get("body")
        if not raw and resp is not None:
            raw = resp.read()
        parsed = None
        if raw:
            try:
                parsed = json.loads(raw)
            except ValueError:
                parsed = {"error": raw.decode("utf-8", "replace") if isinstance(raw, bytes) else str(raw)}
        if status == -1:
            raise IANNError(status, {"error": "cannot reach IANN at %s: %s" % (self.base, info.get("msg"))})
        if status >= 400:
            raise IANNError(status, parsed)
        return parsed


def fail(module, err, **result):
    """Fail with IANN's message, its configuration problems and hints."""
    body = err.body
    msg = str(err)
    problems = body.get("problems") or []
    lines = []
    for p in problems:
        where = p.get("file", "")
        if where:
            where = where.split("/")[-1]
            if p.get("line"):
                where += ":%s" % p["line"]
            where += " "
        line = "%s%s: %s" % (where, p.get("object", ""), p.get("message", ""))
        if p.get("hint"):
            line += " (hint: %s)" % p["hint"]
        if p.get("new") is False:
            line += " [not caused by this change]"
        lines.append(line)
    if lines:
        msg += ": " + "; ".join(lines)
    if err.status == 401:
        msg += " - check iann_token (IANN_TOKEN); create one on your IANN profile page or with iann token create"
    elif err.status == 403:
        msg += " - the token's user needs the admin role for this"
    module.fail_json(msg=msg, status=err.status, problems=problems, **result)


def finish(module, resp, label, **extra):
    result = dict(changed=bool(resp.get("changed")), **extra)
    for k in ("object", "created"):
        if k in resp:
            result[k] = resp[k]
    for w in resp.get("warnings") or []:
        module.warn("%s: %s" % (w.get("object", label), w.get("message", "")))
    diff = resp.get("diff")
    if module._diff and diff is not None:
        result["diff"] = dict(before=diff.get("before", ""), after=diff.get("after", ""),
                              before_header=label, after_header=label)
    module.exit_json(**result)


def object_path(kind, name):
    return "/api/v1/config/%s/%s" % (kind, quote(name, safe=""))


def ensure_object(module, kind, name, state, definition):
    """state=present: the object is exactly definition. absent: it is gone."""
    api = IANN(module)
    query = {"dry_run": 1} if module.check_mode else None
    label = "%s/%s" % (kind, name)
    try:
        if state == "absent":
            resp = api.request("DELETE", object_path(kind, name), query=query)
        else:
            resp = api.request("PUT", object_path(kind, name), body=definition, query=query)
    except IANNError as e:
        fail(module, e, kind=kind, name=name)
    finish(module, resp, label, kind=kind, name=name)


def run_object_module(kind, fields):
    """The main function of a generated per-kind module."""
    spec = dict(CONNECTION_ARGS)
    spec.update(name=dict(type="str", required=True),
                state=dict(type="str", default="present", choices=["present", "absent"]))
    spec.update(fields)
    module = AnsibleModule(argument_spec=spec, supports_check_mode=True)
    definition = clean(dict((k, module.params[k]) for k in fields))
    ensure_object(module, kind, module.params["name"], module.params["state"], definition)


def new_module(spec, **kwargs):
    full = dict(CONNECTION_ARGS)
    full.update(spec)
    return AnsibleModule(argument_spec=full, **kwargs)
