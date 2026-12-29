# FlatJSON protocol version 1

The key words MUST, SHOULD and MAY express requirements, recommendations and options. A message MUST be a single UTF-8 RFC 8259 JSON object. Adjacent stream messages SHOULD be separated by LF. Receivers MUST use JSON boundaries because pretty printing may introduce internal line breaks. The batch API accepts exactly one message.

## Data message

| Member | Constraint |
| --- | --- |
| version | Optional integer literal 1. Absence means version 1. |
| mode | Optional string `flat`, `row` or `column`. Absence means flat. |
| columns | Ordered array of unique JSON strings, required unless referencing a schema. Empty names are permitted. Compare decoded names exactly without normalization. |
| schema | Nonempty string identifying an explicitly registered schema. Mutually exclusive with columns. |
| schemaVersion | Optional unsigned 32-bit integer, allowed only with schema. Defaults to zero. |
| lines | Required JSON array. |
| presence | Optional array of binary strings in record order. |

Senders MUST omit duplicate properties. Strict readers MUST reject duplicate and unknown envelope properties. Permissive batch readers ignore unknown properties and take the last duplicate. Invalid types, unsupported versions or modes, duplicate columns and invalid dimensions MUST always fail. Property order has no significance for batch readers.

Let W be the number of columns and N the number of records. A cell may contain any JSON value, including objects and arrays. Readers MUST use the declared mode, never infer it from nested arrays.

* Flat requires exactly N × W cells. Cell (i,j) is lines[i × W + j].
* Row requires N arrays of W cells. Cell (i,j) is lines[i][j].
* Column requires W arrays of N cells. Cell (i,j) is lines[j][i].

Indices start at zero. W = 0 requires N = 0 and empty lines in every mode. For W > 0 and N = 0, column mode requires W empty arrays. Other modes require empty lines. Nonempty collections of empty objects cannot use a zero-width schema.

All three messages below represent the same two records.

```json
{"columns":["id","tags"],"lines":[1,["a"],2,[]]}
{"mode":"row","columns":["id","tags"],"lines":[[1,["a"]],[2,[]]]}
{"mode":"column","columns":["id","tags"],"lines":[[1,2],[["a"],[]]]}
```

## Presence extension

An absent property occupies a null cell. Without presence the receiver MUST reconstruct every property, losing the difference between missing and explicit null. With presence, exactly N strings of W ASCII bits are required. Bit j of string i is 1 for a present cell, including explicit null, or 0 for an omitted property. A zero requires a null placeholder. The receiver MUST omit that property. This rule applies identically in column mode.

```json
{"columns":["a","b"],"presence":["10","01"],"lines":[null,null,null,3]}
```

This decodes to `[{"a":null},{"b":3}]`. Use only with peers supporting the extension. Number tokens retain their decimal representation during conversion. Consumers SHOULD use arbitrary precision or exact integer parsers where needed.

## Registration and scope

Registration is a separate control message, never implicit in data.

```json
{"schema":"person.v1","columns":["name","last_name","age"]}
{"schema":"person.v1","lines":["jones","doom",33]}
```

A registration MUST include an ID and columns. Both messages MAY specify schemaVersion and their versions MUST match exactly. The registry MUST reject conflicting reuse of an ID. Unknown IDs MUST fail. Exchange registrations through a trusted channel, decode into Schema and call Register. Use a separate registry per trust boundary. Entries persist until Remove or registry disposal. Repeated identical registration is idempotent. Capacity limits count IDs, with no eviction. Limit control message size separately. Coordinate removal with consumers and use a new ID for incompatible updates.

## Streaming profile

All metadata MUST precede lines, which MUST be last. Only flat and row are accepted. Presence, unknown properties and column mode require batch processing. Iteration can yield records before a terminal error. Commit only after the closing envelope if atomicity matters. A truncated message is invalid.
