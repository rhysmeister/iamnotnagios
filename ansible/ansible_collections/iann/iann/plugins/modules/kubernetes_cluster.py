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
module: kubernetes_cluster
short_description: Manage IANN Kubernetes clusters
version_added: 1.0.0
author: Rhys Campbell (@rhysmeister)
description:
  - Makes the IANN Kubernetes cluster O(name) exactly as described by the options, or deletes it, through IANN's configuration API.
  - Options left out are removed from the Kubernetes cluster, so IANN's defaults apply; the task describes the whole Kubernetes cluster.
extends_documentation_fragment:
  - iann.iann.connection
  - iann.iann.config
options:
  name:
    description:
      - The Kubernetes cluster's name.
    type: str
    required: true
  state:
    description:
      - V(present) creates or updates the Kubernetes cluster; V(absent) deletes it.
    type: str
    default: present
    choices: [present, absent]
  context:
    description:
      - "Which kubeconfig context (KUBECONFIG or ~/.kube/config)"
      - "IANN's default: current context."
    type: str
  kubeconfig:
    description:
      - "Which kubeconfig context (KUBECONFIG or ~/.kube/config)"
      - "IANN's default: current context."
    type: str
  all_contexts:
    description:
      - "One cluster per context in the kubeconfig"
      - "IANN's default: false."
    type: bool
  in_cluster:
    description:
      - "Use the pod's service account"
      - "IANN's default: false."
    type: bool
  server:
    description:
      - "Direct API access without a kubeconfig"
    type: str
  token_env:
    description:
      - "Direct API access without a kubeconfig"
    type: str
  token_file:
    description:
      - "Direct API access without a kubeconfig"
    type: str
  ca_file:
    description:
      - "Direct API access without a kubeconfig"
    type: str
  insecure:
    description:
      - "Direct API access without a kubeconfig"
    type: bool
  environment:
    description:
      - "Environment of the cluster's checks"
      - "IANN's default: defaults."
    type: str
  namespace_environments:
    description:
      - "Namespace glob -> environment"
    type: dict
  description:
    description:
      - "Service groups for its checks, and text shown in the UI"
    type: str
  groups:
    description:
      - "Service groups for its checks, and text shown in the UI"
    type: list
    elements: str
  interval:
    description:
      - "How often to poll the cluster, and failures before HARD"
      - "IANN's default: 1m."
      - "A duration such as V(30s), V(5m) or V(1h)."
    type: str
  max_attempts:
    description:
      - "How often to poll the cluster, and failures before HARD"
      - "IANN's default: 2."
    type: int
  namespaces:
    description:
      - "Namespace globs"
      - "IANN's default: all."
    type: list
    elements: str
  exclude_namespaces:
    description:
      - "Namespace globs"
      - "IANN's default: all."
    type: list
    elements: str
  workloads:
    description:
      - "Create per-object checks"
      - "IANN's default: true."
    type: bool
  node_checks:
    description:
      - "Create per-object checks"
      - "IANN's default: true."
    type: bool
  service_checks:
    description:
      - "Create per-object checks"
      - "IANN's default: true."
    type: bool
  thresholds:
    description:
      - "When workloads, nodes and capacity turn WARNING or CRITICAL (below)"
    type: dict
    suboptions:
      restarts_warn:
        description:
          - "Restarts that make a workload WARNING"
          - "IANN's default: 3 / 1h."
        type: int
      restart_window:
        description:
          - "Restarts that make a workload WARNING"
          - "IANN's default: 3 / 1h."
          - "A duration such as V(30s), V(5m) or V(1h)."
        type: str
      pending_after:
        description:
          - "How long a pod may stay Pending"
          - "IANN's default: 5m."
          - "A duration such as V(30s), V(5m) or V(1h)."
        type: str
      capacity_warn:
        description:
          - "Cluster requests vs. allocatable"
          - "IANN's default: 85 / 95."
        type: str
      capacity_crit:
        description:
          - "Cluster requests vs. allocatable"
          - "IANN's default: 85 / 95."
        type: str
      node_usage_warn:
        description:
          - "Node CPU/memory usage (metrics-server)"
          - "IANN's default: 90 / 97."
        type: str
      node_usage_crit:
        description:
          - "Node CPU/memory usage (metrics-server)"
          - "IANN's default: 90 / 97."
        type: str
      cert_warn_days:
        description:
          - "API server / client certificate expiry"
          - "IANN's default: 14."
        type: int
  notes_url:
    description:
      - "Service groups for its checks, and text shown in the UI"
    type: str
  simulate:
    description:
      - "A fake cluster for demos"
      - "IANN's default: false."
    type: bool
"""

EXAMPLES = r"""
- name: Production cluster from a kubeconfig context
  iann.iann.kubernetes_cluster:
    name: prod
    kubeconfig: /etc/iann/kubeconfig
    context: prod-admin
    environment: prod
"""

RETURN = r"""
object:
  description: The Kubernetes cluster as IANN stored it, secrets replaced by C(********).
  returned: when state is present
  type: dict
created:
  description: Whether the Kubernetes cluster was new.
  returned: when state is present
  type: bool
"""

from ansible_collections.iann.iann.plugins.module_utils.iann import run_object_module

FIELDS = dict(
    context=dict(type="str"),
    kubeconfig=dict(type="str"),
    all_contexts=dict(type="bool"),
    in_cluster=dict(type="bool"),
    server=dict(type="str"),
    token_env=dict(type="str", no_log=True),
    token_file=dict(type="str"),
    ca_file=dict(type="str"),
    insecure=dict(type="bool"),
    environment=dict(type="str"),
    namespace_environments=dict(type="dict"),
    description=dict(type="str"),
    groups=dict(type="list", elements="str"),
    interval=dict(type="str"),
    max_attempts=dict(type="int"),
    namespaces=dict(type="list", elements="str"),
    exclude_namespaces=dict(type="list", elements="str"),
    workloads=dict(type="bool"),
    node_checks=dict(type="bool"),
    service_checks=dict(type="bool"),
    thresholds=dict(type="dict", options=dict(
        restarts_warn=dict(type="int"),
        restart_window=dict(type="str"),
        pending_after=dict(type="str"),
        capacity_warn=dict(type="str"),
        capacity_crit=dict(type="str"),
        node_usage_warn=dict(type="str"),
        node_usage_crit=dict(type="str"),
        cert_warn_days=dict(type="int"),
    )),
    notes_url=dict(type="str"),
    simulate=dict(type="bool"),
)


def main():
    run_object_module("kubernetes", FIELDS)


if __name__ == "__main__":
    main()
