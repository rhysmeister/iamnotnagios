#!/usr/bin/python
# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)
#
# GENERATED from IANN's configuration types and its documentation by
# internal/objects/ansible_test.go. Do not edit: run
#   IANN_UPDATE_ANSIBLE=1 go test ./internal/objects -run Ansible

from __future__ import absolute_import, division, print_function

__metaclass__ = type

DOCUMENTATION = r"""
module: downtime
short_description: Manage IANN downtimes (maintenance windows)
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN downtime O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the downtime, so IANN's defaults apply; the task describes the whole downtime.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The downtime's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the downtime; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  hosts:
    description:
      - "Host globs. Covers the hosts and, by default, their services"
    type: list
    elements: str
  host_groups:
    description:
      - "Host group globs, like hosts"
    type: list
    elements: str
  services:
    description:
      - "\"service\" or \"host/service\" globs"
    type: list
    elements: str
  service_groups:
    description:
      - "Service group globs"
    type: list
    elements: str
  environments:
    description:
      - "Environment globs. Narrows the others, or covers a whole environment on its own"
    type: list
    elements: str
  schedule:
    description:
      - "Recurring: \"DAYS HH:MM-HH:MM\", e.g. \"tue 22:00-02:00\", \"daily 01:00-02:00\", \"mon-fri
        12:00-13:00\""
    type: list
    elements: str
  start:
    description:
      - "One-off: \"2006-01-02 15:04\" or RFC 3339"
    type: str
  end:
    description:
      - "One-off: when it ends"
    type: str
  timezone:
    description:
      - "IANA name, e.g. Europe/London, for schedule, start and end"
      - "IANN's default: the server's."
    type: str
  comment:
    description:
      - "Why: shown with the downtime"
    type: str
  include_services:
    description:
      - "With hosts or host_groups: also cover the hosts' services"
      - "IANN's default: true."
    type: bool
"""

EXAMPLES = r"""
- name: Silence the web servers while this playbook patches them
  iann.iann.downtime:
    name: patch-web
    hosts: ["web*"]
    start: "{{ now(utc=true).strftime('%Y-%m-%dT%H:%M:%SZ') }}"
    end: "{{ '%Y-%m-%dT%H:%M:%SZ' | strftime(now().timestamp() + 7200, utc=true) }}"
    comment: Patching with Ansible

- name: Every Tuesday night, in London time
  iann.iann.downtime:
    name: patch-tuesday
    host_groups: [linux]
    schedule: "tue 22:00-02:00"
    timezone: Europe/London
"""

RETURN = r"""
object:
  description: The downtime as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the downtime was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    hosts=dict(type="list", elements="str"),
    host_groups=dict(type="list", elements="str"),
    services=dict(type="list", elements="str"),
    service_groups=dict(type="list", elements="str"),
    environments=dict(type="list", elements="str"),
    schedule=dict(type="list", elements="str"),
    start=dict(type="str"),
    end=dict(type="str"),
    timezone=dict(type="str"),
    comment=dict(type="str"),
    include_services=dict(type="bool"),
)


def main():
    run_object_module("downtimes", FIELDS)


if __name__ == "__main__":
    main()
