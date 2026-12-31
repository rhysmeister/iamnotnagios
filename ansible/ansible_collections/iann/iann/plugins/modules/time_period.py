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
module: time_period
short_description: Manage IANN time periods (business hours, holidays)
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN time period O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the time period, so IANN's defaults apply; the task describes the whole time period.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The time period's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the time period; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  schedule:
    description:
      - "Weekly windows: \"mon-fri 08:00-18:00\""
    type: list
    elements: str
  dates:
    description:
      - "Whole days: \"2026-12-25\""
    type: list
    elements: str
  timezone:
    description:
      - "IANA name, e.g. Europe/London"
      - "IANN's default: the server's."
    type: str
  exclude:
    description:
      - "Time periods to take out, e.g. holidays"
    type: list
    elements: str
  description:
    description:
      - "Shown in the UI"
    type: str
"""

EXAMPLES = r"""
- name: Office hours in London, without bank holidays
  iann.iann.time_period:
    name: business-hours
    schedule: "mon-fri 08:00-18:00"
    timezone: Europe/London
    exclude: [uk-bank-holidays]

- name: Bank holidays
  iann.iann.time_period:
    name: uk-bank-holidays
    dates: ["2026-12-25", "2026-12-26", "2027-01-01"]
"""

RETURN = r"""
object:
  description: The time period as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the time period was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    schedule=dict(type="list", elements="str"),
    dates=dict(type="list", elements="str"),
    timezone=dict(type="str"),
    exclude=dict(type="list", elements="str"),
    description=dict(type="str"),
)


def main():
    run_object_module("time_periods", FIELDS)


if __name__ == "__main__":
    main()
