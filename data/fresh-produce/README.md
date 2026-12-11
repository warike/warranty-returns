# Fresh-produce re-run

The same test as the October warranty desk, on fresh-produce arrival claims:
the same three models, the same request, the same three question types and
the same shape of policy. Only the records, the question wording and the
answer the policy is allowed to take change. The records and questions live
in [`produce.go`](../../produce.go).

## The records

Five arrival claims, invented for the test. Each is the receiver's claim, the
arrival inspector's note and the temperature logger.

| Record | Receiver says | Inspector finds | A person would |
|---|---|---|---|
| Avocados | not ripening evenly, rubbery | dry matter 19.2 % under the 21 % spec, picked too early, logger normal | credit |
| Blueberries | soft fruit, grey mould in 15 % of punnets | 9 hours at 14 C at the hub, set point 0.5 C | review |
| Strawberries | bruised and leaking | bottom layers crushed, forklift marks, logger normal | review |
| Mangoes | overripe, harvested too late | mixed ripeness, 4 hours at 16 C on unloading, sap burn | review |
| Table grapes | brown stems, berries dropping | within spec, photos show another lot | review |

## The questions

| Id | Kind | Question |
|---|---|---|
| `match` | yes/no | Does the arrival inspection support the problem the receiver claimed? |
| `cause` | choice | `grower`, `cold_chain`, `handling` or `none` |
| `reject` | score | 0 (clearly credit) to 4 (clearly reject) |

The supplier's credit goes out with no human only when the cause is `grower`
at 0.70 or more, the claim is supported at 0.70 or more, and the reject score
is 1.0 or less. Anything else, or a missing answer, goes to a person.

## Run

```sh
go run . -desk produce -repeat 15 -out data/fresh-produce/results-$(date -u +%F).json
```

One answer pass over the five records, then fifteen more timed calls per
model on the avocado record. The file holds every call: the record, the
model, the answers with their probabilities, the action, the input tokens the
API reported, the milliseconds and any error, with the date it ran.

## Results

Not measured yet. No results file is in this folder until a run with real
keys writes one; nothing here is estimated.
