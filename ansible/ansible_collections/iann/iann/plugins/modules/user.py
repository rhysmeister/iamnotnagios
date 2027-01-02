#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: user
short_description: Manage IANN users
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Creates, changes, disables and deletes IANN user accounts through IANN's users API, as the B(Users) page does.
  - Unlike the configuration modules, options left out keep their current value, so a task can change one field of
    an account (for example the role of a user that signs in with single sign-on) and leave the rest alone.
  - Users are kept in IANN's C(data/users.json), not in its configuration files.
extends_documentation_fragment:
  - iann.iann.connection
options:
  name:
    description:
      - The username. Letters, digits, C(.), C(_), C(@) and C(-), up to 64 characters.
    type: str
    required: true
    aliases: [username]
  full_name:
    description:
      - The user's display name.
    type: str
  email:
    description:
      - The user's email address, used by their alert subscriptions and password resets.
      - Required to create a user, and to change a user that has none (such as the admin IANN creates on its first start).
    type: str
  role:
    description:
      - V(viewer) reads; V(operator) also acknowledges, rechecks and tests connections; V(admin) does everything,
        including managing users and changing configuration.
      - A new user without a role is a V(viewer).
    type: str
    choices: [admin, operator, viewer]
  environments:
    description:
      - The environments the user may see. An empty list means all of them. Admins always see everything.
    type: list
    elements: str
  disabled:
    description:
      - A disabled user can't sign in, and their sessions and API tokens stop working.
    type: bool
  password:
    description:
      - The password, at least 10 characters. Required to create a user.
      - IANN stores only a bcrypt hash and can't tell whether a password is already set, so by default it is set only
        when the user is created (see O(update_password)).
      - Users that sign in with single sign-on have no IANN password.
    type: str
  update_password:
    description:
      - V(on_create) sets O(password) only for a new user. V(always) sets it on every run, which then always reports
        a change.
    type: str
    default: on_create
    choices: [on_create, always]
  must_change_password:
    description:
      - Make the user choose a new password at their next sign-in. Applies when O(password) is set.
    type: bool
    default: false
  state:
    description:
      - V(present) creates or updates the user; V(absent) deletes it and its API tokens.
    type: str
    default: present
    choices: [present, absent]
notes:
  - Needs the API token of an C(admin).
  - IANN refuses to delete, disable or demote the last active admin, and the token's own user can't delete itself.
  - Supports check mode and diff mode. The password never appears in a diff or in the result.
"""

EXAMPLES = r"""
- name: An operator for production and staging
  iann.iann.user:
    name: alice
    full_name: Alice Example
    email: alice@example.com
    role: operator
    environments: [prod, staging]
    password: "{{ vault_alice_initial_password }}"
    must_change_password: true

- name: Make an SSO user an admin, leaving the rest as it is
  iann.iann.user:
    name: bob@example.com
    role: admin

- name: Disable an account
  iann.iann.user:
    name: carol
    disabled: true

- name: Delete an account
  iann.iann.user:
    name: dave
    state: absent
"""

RETURN = r"""
user:
  description: The account as IANN has it after the task (in check mode, as it would be). No password or hash.
  returned: when state is present
  type: dict
  sample:
    username: alice
    name: Alice Example
    email: alice@example.com
    role: operator
    environments: [prod, staging]
    disabled: false
    must_change_password: true
    source: ""
created:
  description: Whether the user was created.
  returned: always
  type: bool
password_changed:
  description: Whether the password was set.
  returned: always
  type: bool
"""

from ansible.module_utils.six.moves.urllib.parse import quote

from ansible_collections.iann.iann.plugins.module_utils.iann import IANN, IANNError, fail, new_module

# Module option -> field of IANN's user (/api/users).
OPTIONS = {"full_name": "name", "email": "email", "role": "role",
           "environments": "environments", "disabled": "disabled"}
FIELDS = list(OPTIONS.values())
SHOWN = ["username", "name", "email", "role", "environments", "disabled",
         "must_change_password", "source", "created", "last_login"]


def same(field, a, b):
    if field == "environments":
        return sorted(a or []) == sorted(b or [])
    if field in ("name", "email"):
        return (a or "") == (b or "")
    return a == b


def render(u):
    if not u:
        return ""
    lines = []
    for k in ("username", "name", "email", "role", "environments", "disabled"):
        v = u.get(k)
        if k == "environments":
            v = "[%s]" % ", ".join(v or []) if v else "[] (all)"
        elif isinstance(v, bool):
            v = "true" if v else "false"
        lines.append("%s: %s" % (k, v if v is not None else ""))
    return "\n".join(lines) + "\n"


def public(u):
    return dict((k, u.get(k)) for k in SHOWN if k in u) if u else None


def main():
    module = new_module(dict(
        name=dict(type="str", required=True, aliases=["username"]),
        full_name=dict(type="str"),
        email=dict(type="str"),
        role=dict(type="str", choices=["admin", "operator", "viewer"]),
        environments=dict(type="list", elements="str"),
        disabled=dict(type="bool"),
        password=dict(type="str", no_log=True),
        update_password=dict(type="str", default="on_create", choices=["on_create", "always"], no_log=False),
        must_change_password=dict(type="bool", default=False, no_log=False),
        state=dict(type="str", default="present", choices=["present", "absent"]),
    ), supports_check_mode=True)
    p = module.params
    name = p["name"]
    api = IANN(module)
    path = "/api/users/" + quote(name, safe="")
    result = dict(changed=False, created=False, password_changed=False, name=name)

    try:
        current = None
        for u in api.request("GET", "/api/users") or []:
            if u.get("username") == name:
                current = u
                break

        if p["state"] == "absent":
            if current:
                result["changed"] = True
                if not module.check_mode:
                    api.request("DELETE", path)
            if module._diff:
                result["diff"] = dict(before=render(current), after="", before_header=name, after_header=name)
            module.exit_json(**result)

        if current is None:
            if not p["password"]:
                module.fail_json(msg="password is required to create user %s" % name, **result)
            want = dict(username=name, name="", email="", role="viewer", environments=[], disabled=False,
                        must_change_password=p["must_change_password"], source="")
        else:
            want = dict(current)
        for opt, field in OPTIONS.items():
            if p[opt] is not None:
                want[field] = p[opt]
        update = dict((field, want[field]) for field in FIELDS)
        changing = current is None or any(not same(field, current.get(field), want[field]) for field in FIELDS)
        if changing and not (want.get("email") or "").strip():
            module.fail_json(msg="email is required to %s user %s" % ("create" if current is None else "change", name), **result)

        if current is None:
            result.update(changed=True, created=True, password_changed=True)
            if not module.check_mode:
                body = dict(update, username=name, password=p["password"],
                            must_change_password=p["must_change_password"])
                api.request("POST", "/api/users", body=body)
                # Creating doesn't take "disabled".
                if want["disabled"]:
                    api.request("PUT", path, body=update)
        else:
            if any(not same(field, current.get(field), want[field]) for field in FIELDS):
                result["changed"] = True
                if not module.check_mode:
                    api.request("PUT", path, body=update)
            if p["password"] and p["update_password"] == "always":
                result.update(changed=True, password_changed=True)
                want["must_change_password"] = p["must_change_password"]
                if not module.check_mode:
                    api.request("PUT", path + "/password",
                                body=dict(password=p["password"], must_change_password=p["must_change_password"]))

        after = want
        if result["changed"] and not module.check_mode:
            for u in api.request("GET", "/api/users") or []:
                if u.get("username") == name:
                    after = u
                    break
    except IANNError as e:
        fail(module, e, **result)

    result["user"] = public(after)
    if module._diff:
        before, now = render(current), render(after)
        if result["password_changed"]:
            now += "password: (set)\n"
        result["diff"] = dict(before=before, after=now, before_header=name, after_header=name)
    module.exit_json(**result)


if __name__ == "__main__":
    main()
