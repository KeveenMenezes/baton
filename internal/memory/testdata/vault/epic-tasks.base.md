```base
filters:
  and:
    - file.inFolder("tasks")
    - file.hasProperty("stage")
    - epic == this
views:
  - type: table
    name: Tasks
    groupBy:
      property: note.stage
      direction: ASC
    order:
      - file.name
      - title
      - ticket
      - prs
      - parked
      - closed
```
