# -*- coding: utf-8 -*-
# Copyright: IANN contributors
# GNU General Public License v3.0+ (see LICENSE or https://www.gnu.org/licenses/gpl-3.0.txt)

from __future__ import absolute_import, division, print_function

__metaclass__ = type


class ModuleDocFragment(object):
    # For the modules that change IANN's configuration (not users).
    DOCUMENTATION = r"""
options: {}
notes:
  - Changes are written to IANN's own file C(data/objects.yaml). Your hand-written YAML files are never changed;
    objects defined there can be read but not changed through the API.
  - Every change is checked against the whole IANN configuration before it is saved; a change that would make it
    invalid fails with IANN's problems and hints.
  - Supports check mode (IANN validates the change without saving it) and diff mode.
"""
