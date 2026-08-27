---
Title: Byte-range sizing investigation for duplicate-bytes-check
Ticket: DBC-1
Status: active
Topics:
    - duplicate-detection
    - performance
    - go
    - benchmarking
DocType: index
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://cmd/benchrange/main.go
      Note: sweep harness with -evict cold-cache
    - Path: repo://cmd/dupfind/main.go
      Note: CLI entrypoint
    - Path: repo://cmd/gencorpus/main.go
      Note: reproducible three-population corpus generator
    - Path: repo://pkg/dupfind/dupfind.go
      Note: 'library: pipeline, key construction, Run/Stats, EvictPages'
    - Path: repo://pkg/dupfind/dupfind_test.go
      Note: tests pinning the false positive, key injectivity, path validation
    - Path: repo://pkg/dupfind/evict_linux.go
      Note: fadvise-based page eviction for cold benchmarking
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/plot.py
      Note: matplotlib plotting script for the five plots
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/plot_io.py
      Note: I/O plotting script (plot-06, plot-07)
ExternalSources: []
Summary: ""
LastUpdated: 2026-08-26T19:47:12.877185469-04:00
WhatFor: ""
WhenToUse: ""
---









# Byte-range sizing investigation for duplicate-bytes-check

## Overview

<!-- Provide a brief overview of the ticket, its goals, and current status -->

## Key Links

- **Related Files**: See frontmatter RelatedFiles field
- **External Sources**: See frontmatter ExternalSources field

## Status

Current status: **active**

## Topics

- duplicate-detection
- performance
- go
- benchmarking

## Tasks

See [tasks.md](./tasks.md) for the current task list.

## Changelog

See [changelog.md](./changelog.md) for recent changes and decisions.

## Structure

- design/ - Architecture and design documents
- reference/ - Prompt packs, API contracts, context summaries
- playbooks/ - Command sequences and test procedures
- scripts/ - Temporary code and tooling
- various/ - Working notes and research
- archive/ - Deprecated or reference-only artifacts
