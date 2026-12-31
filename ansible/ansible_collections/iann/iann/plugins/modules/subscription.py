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
module: subscription
short_description: Manage IANN alert subscriptions
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN subscription O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the subscription, so IANN's defaults apply; the task describes the whole subscription.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The subscription's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the subscription; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  to:
    description:
      - "Email addresses"
    type: list
    elements: str
  environments:
    description:
      - "Match criteria (globs). All given must match"
      - "IANN's default: all."
    type: list
    elements: str
  hosts:
    description:
      - "Match criteria (globs). All given must match"
      - "IANN's default: all."
    type: list
    elements: str
  host_groups:
    description:
      - "Match criteria (globs). All given must match"
      - "IANN's default: all."
    type: list
    elements: str
  services:
    description:
      - "Match criteria (globs). All given must match"
      - "IANN's default: all."
    type: list
    elements: str
  service_groups:
    description:
      - "Match criteria (globs). All given must match"
      - "IANN's default: all."
    type: list
    elements: str
  namespaces:
    description:
      - "Match criteria (globs). All given must match"
      - "IANN's default: all."
    type: list
    elements: str
  states:
    description:
      - "WARNING, CRITICAL, UNKNOWN, RECOVERY, ACK, DOWNTIME"
      - "IANN's default: all but ACK and DOWNTIME."
    type: list
    elements: str
  rollup:
    description:
      - "0s = send immediately"
      - "IANN's default: default_rollup."
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  renotify:
    description:
      - "Repeat a HARD problem this often until it is acknowledged or recovers; 0s = never. At least 1m"
      - "IANN's default: default_renotify."
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  period:
    description:
      - "A time period: send only inside it (see Time periods)"
    type: str
  catch_up:
    description:
      - "With period: when it begins, send the problems still open"
      - "IANN's default: false."
    type: bool
  escalate:
    description:
      - "Escalation tiers, each with after, to and webhooks (table below): more recipients while the
        problem stays unacknowledged"
    type: list
    elements: dict
  webhooks:
    description:
      - "Webhook names. A subscription needs to, webhooks or both"
    type: list
    elements: str
"""

EXAMPLES = r"""
- name: Page on-call for production
  iann.iann.subscription:
    name: oncall
    environments: [prod]
    states: [CRITICAL, RECOVERY]
    webhooks: [ops-slack]
    to: [oncall@example.com]
"""

RETURN = r"""
object:
  description: The subscription as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the subscription was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    to=dict(type="list", elements="str"),
    environments=dict(type="list", elements="str"),
    hosts=dict(type="list", elements="str"),
    host_groups=dict(type="list", elements="str"),
    services=dict(type="list", elements="str"),
    service_groups=dict(type="list", elements="str"),
    namespaces=dict(type="list", elements="str"),
    states=dict(type="list", elements="str"),
    rollup=dict(type="str"),
    renotify=dict(type="str"),
    period=dict(type="str"),
    catch_up=dict(type="bool"),
    escalate=dict(type="list", elements="dict"),
    webhooks=dict(type="list", elements="str"),
)


def main():
    run_object_module("subscriptions", FIELDS)


if __name__ == "__main__":
    main()
