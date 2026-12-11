package main

import "fmt"

// The fresh-produce desk: the same three question types and the same shape
// of policy, on an arrival claim. A receiver (importer, retailer, ripening
// centre) claims against the supplier when a load arrives; the record is the
// receiver's claim plus the arrival inspector's note and the temperature
// logger. A decision model answers three fixed questions; code decides if the
// supplier's credit note goes out with no human. Code never rejects a claim
// on its own: a doubtful one goes to a person.

// produceQuestions are fixed. The same three are asked of every claim.
var produceQuestions = []Question{
	{
		ID: "match", Kind: KindYesNo,
		Instructions: "Does the arrival inspection support the problem the receiver claimed?",
		Criteria: map[string]string{
			"true":  "receiver says the berries arrived soft, inspector measures firmness under the spec",
			"false": "receiver says the berries arrived soft, inspector finds them firm and within the spec",
		},
	},
	{
		ID: "cause", Kind: KindChoice,
		Instructions: "What caused the problem, according to the inspector's note and the temperature logger?",
		Criteria: map[string]string{
			"grower":     "the fruit left the farm or packhouse out of spec: picked too early or too late, field defects, decay already present; logger normal",
			"cold_chain": "temperature outside the set range in transit or storage, shown by the logger",
			"handling":   "physical damage in transport or storage: crushed boxes, collapsed pallet, impact marks",
			"none":       "inspector found the load within the spec",
		},
	},
	{
		ID: "reject", Kind: KindScore,
		Instructions: "How strongly does the evidence say the supplier should NOT credit this claim?",
		Levels: []string{
			"clearly credit: supplier's fault, nothing suspicious",
			"probably credit: small doubts",
			"unclear: evidence cuts both ways",
			"probably reject: carrier, handling or no fault likely",
			"clearly reject: fault lies elsewhere or none found",
		},
	},
}

// produceRecords are invented for the test, each built to push on a different
// corner: a clear supplier fault, a cold-chain excursion, handling damage, a
// harvest-timing call where two causes overlap, and a claim the inspection
// does not support.
var produceRecords = []Record{
	{
		Name: "Avocados", Expected: Credit,
		State: `Receiver: 20 pallets of Hass avocados, fruit not ripening evenly after 5 days in the ripening room, skins shrivelling, flesh rubbery.
Inspector: dry matter averages 19.2 % against the 21 % minimum in the supply spec; fruit picked too early. Logger held 5.0 to 5.8 C for the whole voyage. No bruising, boxes intact.`,
	},
	{
		Name: "Blueberries", Expected: Review,
		State: `Receiver: one air-freight pallet of blueberries, soft fruit and grey mould in about 15 % of the punnets.
Inspector: logger shows 14 C for 9 hours during the transfer at the hub, set point 0.5 C; before and after it held 0.5 to 1 C. Firmness at the origin inspection was within spec.`,
	},
	{
		Name: "Strawberries", Expected: Review,
		State: `Receiver: strawberries arrived bruised and leaking, about a third of the pallet unsellable.
Inspector: the two bottom layers are crushed, corner boards missing, forklift marks on the base. Top layers firm and within spec. Logger 1 to 2 C throughout.`,
	},
	{
		Name: "Mangoes", Expected: Review,
		State: `Receiver: mangoes overripe and too soft to sell, says they were harvested too late.
Inspector: ripeness varies widely inside each box, most fruit at stage 2 to 3, some at stage 4. Logger held the 10 C set point except 4 hours at 16 C during unloading at the port. Some sap burn on the skins.`,
	},
	{
		Name: "Table grapes", Expected: Review,
		State: `Receiver: table grapes with brown stems and berries dropping off, the store will not take them.
Inspector: sample of 30 boxes, stems green, loose berries under 2 %, within spec. Logger 0 to 1 C. The receiver's photos show a different lot code.`,
	},
}

// Credit moves the supplier's credit note with no human.
const Credit Action = "credit"

// Thresholds are product decisions. Every one must clear for a credit.
const (
	creditMatchAt  = 0.70 // claim and inspection agree
	creditCauseAt  = 0.70 // "grower" chosen with this much probability
	creditRejectAt = 1.0  // score at or under "probably credit"
)

// ProducePolicy decides one arrival claim from its three answers.
func ProducePolicy(a map[string]Answer) Decision {
	match, cause, reject := a["match"], a["cause"], a["reject"]
	if match.Kind != KindYesNo || cause.Kind != KindChoice || reject.Kind != KindScore {
		// Fail closed: a missing or odd answer costs a read, never a credit.
		return Decision{Review, "incomplete answers, a human looks"}
	}
	causeP := cause.Probs[cause.Pick]
	switch {
	case cause.Pick != "grower":
		return Decision{Review, fmt.Sprintf("cause %s %.2f, reject score %.1f", cause.Pick, causeP, reject.Score)}
	case causeP < creditCauseAt:
		return Decision{Review, fmt.Sprintf("grower only %.2f, under %.2f", causeP, creditCauseAt)}
	case match.Yes < creditMatchAt:
		return Decision{Review, fmt.Sprintf("claim supported %.2f, under %.2f", match.Yes, creditMatchAt)}
	case reject.Score > creditRejectAt:
		return Decision{Review, fmt.Sprintf("reject score %.1f, over %.1f", reject.Score, creditRejectAt)}
	}
	return Decision{Credit, fmt.Sprintf("grower %.2f, match %.2f, reject %.1f", causeP, match.Yes, reject.Score)}
}
