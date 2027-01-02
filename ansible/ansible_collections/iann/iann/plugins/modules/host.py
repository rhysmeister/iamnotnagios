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
module: host
short_description: Manage IANN hosts
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN host O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the host, so IANN's defaults apply; the task describes the whole host.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The host's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the host; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  address:
    description:
      - "IP or DNS name"
      - "IANN's default: name."
    type: str
  description:
    description:
      - "Shown in the UI; notes_url becomes a Runbook button"
    type: str
  environment:
    description:
      - "Environment the host and its checks belong to"
      - "IANN's default: defaults."
    type: str
  groups:
    description:
      - "Host groups (created if undeclared)"
    type: list
    elements: str
  parents:
    description:
      - "Hosts this one is reached through (router, switch, hypervisor). When all are down it is
        unreachable and does not alert. See Dependencies"
    type: list
    elements: str
  check:
    description:
      - "Check/command, or \"none\""
      - "IANN's default: host-alive."
    type: str
  connection:
    description:
      - "How IANN reaches the host: ssh | docker | kubectl | winrm | local (see Connections)"
      - "IANN's default: its block's type, else defaults.connection, else local."
    type: str
  ssh:
    description:
      - "SSH settings (below); implies connection: ssh"
    type: dict
    suboptions:
      enabled:
        description:
          - "false: run this host's checks locally even though defaults.connection is ssh"
          - "IANN's default: true with an ssh block."
        type: bool
      user:
        description:
          - "SSH login user"
          - "IANN's default: ssh.user."
        type: str
      port:
        description:
          - "SSH port"
          - "IANN's default: 22."
        type: int
      key_file:
        description:
          - "Private key for this host"
          - "IANN's default: IANN's key."
        type: str
      password_env:
        description:
          - "Environment variable with a password (key login is preferred)"
        type: str
      via:
        description:
          - "Jump host: an ssh host's name, or [user@]address[:port] (see Connections)"
        type: str
  docker:
    description:
      - "Docker settings (below); implies connection: docker"
    type: dict
    suboptions:
      container:
        description:
          - "Container name or ID"
          - "IANN's default: the host's address."
        type: str
      user:
        description:
          - "User to run as in the container"
          - "IANN's default: the image's."
        type: str
      socket:
        description:
          - "Docker API: unix:///path or tcp://host:port. With via: on the via host (default
            unix:///var/run/docker.sock)"
          - "IANN's default: docker.socket."
        type: str
      via:
        description:
          - "Reach the Docker API through this SSH host: a host's name, or [user@]address[:port]"
        type: str
  kubectl:
    description:
      - "kubectl settings (below); implies connection: kubectl"
    type: dict
    suboptions:
      pod:
        description:
          - "Pod name"
          - "IANN's default: the host's address."
        type: str
      namespace:
        description:
          - "Namespace of the pod"
          - "IANN's default: kubectl.namespace."
        type: str
      container:
        description:
          - "Container in the pod"
          - "IANN's default: the pod's default."
        type: str
      cluster:
        description:
          - "A kubernetes[] entry whose kubeconfig and context to use"
        type: str
      context:
        description:
          - "kubeconfig context"
          - "IANN's default: kubectl.context."
        type: str
      kubeconfig:
        description:
          - "kubeconfig file"
          - "IANN's default: kubectl.kubeconfig."
        type: str
      via:
        description:
          - "Reach the API server through this SSH host: a host's name, or [user@]address[:port]"
        type: str
  winrm:
    description:
      - "WinRM settings (below); implies connection: winrm"
    type: dict
    suboptions:
      user:
        description:
          - "user, DOMAIN\\user or user@domain"
          - "IANN's default: winrm.user."
        type: str
      password_env:
        description:
          - "Environment variable with the password"
          - "IANN's default: winrm.password_env."
        type: str
      port:
        description:
          - "WinRM port"
          - "IANN's default: 5985 / 5986 with https."
        type: int
      https:
        description:
          - "Use the HTTPS listener"
          - "IANN's default: winrm.https."
        type: bool
      insecure:
        description:
          - "HTTPS: don't verify the certificate"
          - "IANN's default: winrm.insecure."
        type: bool
      auth:
        description:
          - "ntlm | basic"
          - "IANN's default: winrm.auth."
        type: str
  profiles:
    description:
      - "Service bundles to add, e.g. [linux]"
    type: list
    elements: str
  vars:
    description:
      - "Custom macros"
    type: dict
  tags:
    description:
      - "Shown in the UI; notes_url becomes a Runbook button"
    type: list
    elements: str
  notes:
    description:
      - "Shown in the UI; notes_url becomes a Runbook button"
    type: str
  notes_url:
    description:
      - "Shown in the UI; notes_url becomes a Runbook button"
    type: str
"""

EXAMPLES = r"""
- name: Monitor a Linux host over SSH
  iann.iann.host:
    name: web01
    address: 10.0.0.11
    environment: prod
    groups: [web]
    profiles: [linux]
    ssh:
      user: iann

- name: Remove a host
  iann.iann.host:
    name: web99
    state: absent
"""

RETURN = r"""
object:
  description: The host as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the host was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    address=dict(type="str"),
    description=dict(type="str"),
    environment=dict(type="str"),
    groups=dict(type="list", elements="str"),
    parents=dict(type="list", elements="str"),
    check=dict(type="str"),
    connection=dict(type="str"),
    ssh=dict(type="dict", options=dict(
        enabled=dict(type="bool"),
        user=dict(type="str"),
        port=dict(type="int"),
        key_file=dict(type="str"),
        password_env=dict(type="str", no_log=True),
        via=dict(type="str"),
    )),
    docker=dict(type="dict", options=dict(
        container=dict(type="str"),
        user=dict(type="str"),
        socket=dict(type="str"),
        via=dict(type="str"),
    )),
    kubectl=dict(type="dict", options=dict(
        pod=dict(type="str"),
        namespace=dict(type="str"),
        container=dict(type="str"),
        cluster=dict(type="str"),
        context=dict(type="str"),
        kubeconfig=dict(type="str"),
        via=dict(type="str"),
    )),
    winrm=dict(type="dict", options=dict(
        user=dict(type="str"),
        password_env=dict(type="str", no_log=True),
        port=dict(type="int"),
        https=dict(type="bool"),
        insecure=dict(type="bool"),
        auth=dict(type="str"),
    )),
    profiles=dict(type="list", elements="str"),
    vars=dict(type="dict"),
    tags=dict(type="list", elements="str"),
    notes=dict(type="str"),
    notes_url=dict(type="str"),
)


def main():
    run_object_module("hosts", FIELDS)


if __name__ == "__main__":
    main()
