
<!--

Update milestone placeholders below

-->


## :paperclips: Cross Functional Programs

## :runner: Runner Core

#### :bug: Bugs ~"Runner::P1" 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab-runner" and milestone = "%%.%" and label = ("type::bug", "Category:Runner Core")

```

#### :sparkles:  Features ~"Runner::P1" 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab-runner" and milestone = "%%.%" and label = ("type::feature", "Category:Runner Core")

```

#### :tools: Maintenance ~"Runner::P1" 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab-runner" and milestone = "%%.%" and label=("type::maintenance", "Category:Runner Core")

```

~Stretch 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab-runner" and milestone = "%%.%" and label=("stretch", "Category:Runner Core") and opened=true

```

## :roller_coaster: Runner Fleet

#### :bug: Bugs ~"Runner::P1" 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab" and milestone = "%%.%" and label=("type::bug", "Fleet Visibility")

```

#### :sparkles:  Features ~"Runner::P1" 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab" and milestone = "%%.%" and label=("type::feature", "Category:Fleet Visibility")

```

#### :tools: Maintenance ~"Runner::P1" 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab" and milestone = "%%.%" and label=("type::maintenance", "Category:Fleet Visibility")

```

~Stretch 

```glql
---
display: table
fields: title, epic, assignees, healthStatus, state, labels("workflow::*")
---

project="gitlab-org/gitlab" and milestone = "%%.%" and label=("stretch", "Category:Fleet Visibility") and opened=true

```