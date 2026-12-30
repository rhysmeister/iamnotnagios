# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)

from __future__ import absolute_import, division, print_function

__metaclass__ = type


class ModuleDocFragment(object):
    DOCUMENTATION = r"""
options:
  iann_url:
    description:
      - Base URL of the IANN server, for example C(https://iann.example.com).
      - If not set, the environment variable E(IANN_URL) is used.
    type: str
    required: true
  iann_token:
    description:
      - An IANN API token (C(iann_...)), created on the IANN profile page or with C(iann token create USER -name ansible).
      - Changing configuration needs a token of a user with the C(admin) role.
      - If not set, the environment variable E(IANN_TOKEN) is used.
    type: str
    required: true
  validate_certs:
    description:
      - Verify the IANN server's TLS certificate.
    type: bool
    default: true
  iann_timeout:
    description:
      - Seconds to wait for IANN to answer.
    type: int
    default: 30
notes:
  - Changes are written to IANN's own file C(data/objects.yaml). Your hand-written YAML files are never changed;
    objects defined there can be read but not changed through the API.
  - Every change is checked against the whole IANN configuration before it is saved; a change that would make it
    invalid fails with IANN's problems and hints.
  - Supports check mode (IANN validates the change without saving it) and diff mode.
"""
