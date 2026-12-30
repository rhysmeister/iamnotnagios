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
module: webhook
short_description: Manage IANN webhooks (Slack, Teams, PagerDuty...)
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN webhook O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the webhook, so IANN's defaults apply; the task describes the whole webhook.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The webhook's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the webhook; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  type:
    description:
      - "slack | teams | discord | google_chat | mattermost | generic"
      - "IANN's default: generic."
    type: str
  url:
    description:
      - "One of the two; url_env names an environment variable"
    type: str
  url_env:
    description:
      - "One of the two; url_env names an environment variable"
    type: str
  method:
    description:
      - "generic only"
      - "IANN's default: POST."
    type: str
  headers:
    description:
      - "Values may use ${NAME}"
    type: dict
  body:
    description:
      - "generic only"
      - "IANN's default: JSON."
    type: str
  content_type:
    description:
      - "generic only"
      - "IANN's default: application/json."
    type: str
  timeout:
    description:
      - "Per attempt"
      - "IANN's default: 10s."
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
"""

EXAMPLES = r"""
- name: Slack channel, URL from the IANN server's environment
  iann.iann.webhook:
    name: ops-slack
    type: slack
    url_env: IANN_SLACK_OPS
"""

RETURN = r"""
object:
  description: The webhook as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the webhook was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    type=dict(type="str"),
    url=dict(type="str", no_log=True),
    url_env=dict(type="str"),
    method=dict(type="str"),
    headers=dict(type="dict", no_log=True),
    body=dict(type="str"),
    content_type=dict(type="str"),
    timeout=dict(type="str"),
)


def main():
    run_object_module("webhooks", FIELDS)


if __name__ == "__main__":
    main()
