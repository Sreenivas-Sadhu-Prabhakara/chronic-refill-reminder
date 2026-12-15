# Chronic Refill Reminder

A free, single-binary refill-timing register for an independent pharmacy in India or the Philippines. It works out **how long the quantity you dispensed actually lasts** against the regimen it was dispensed on, shows you who runs out this week, and **prepares** the reminder for you to send from your own phone.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes **no outbound network call of any kind** — there is no messaging gateway in this program.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

**Explainer and worked examples:** <https://sreenivas-sadhu-prabhakara.github.io/chronic-refill-reminder/>

## What it does

A pharmacy does not lose a hypertension patient to the shop down the road. It loses them to the Tuesday nobody remembered to call.

- **Counts the supply.** Quantity dispensed against the regimen, in exact integer arithmetic on thousandths of a tablet. Half a tablet twice a day, one and a half once a day, two a day for a week and then one — all of it exact, with no float anywhere near a date.
- **Refuses to guess.** An as-needed inhaler lasts as long as the patient needs it, which nobody at the counter knows. Supplies that cannot be counted are listed with the reason and **no date at all**.
- **Prepares, never sends.** A drafted message plus a `wa.me` or `sms:` link that opens *your* messaging app on *your* device with the text already typed. The worklist records *prepared* when the tool drafts one, and *sent* only when a person ticks to say they sent it.
- **Stacks an early refill** behind the supply still in hand instead of restarting the clock, and counts the days a late patient went without.
- **Keeps whole-number loyalty points** — a flat award per fill, points per whole rupee or peso, and a bonus for collecting before running out.

### A worked example

```
Amlodipine 5 mg · half a tablet twice a day · 30 tablets · dispensed 1 February
  half a tablet twice a day   =  1 tablet a day
  30 tablets / 1 a day        =  30 whole days
  covers                         1 Feb .. 2 Mar
  runs out                       3 Mar
  reminder due (7-day lead)      24 Feb

30 tablets · two a day for 7 days, then one a day · from 1 January
  step 1   7 days x 2 a day  = 14 tablets    1 Jan .. 7 Jan
  step 2   16 left / 1 a day = 16 days       8 Jan .. 23 Jan
  23 days of supply, runs out 24 January

30 tablets · two tablets twice a day (4 a day) · from 1 January
  7 whole days = 28 tablets                  1 Jan .. 7 Jan
  2 tablets left — half of the eighth day's four
  runs out 8 January, with the part day reported, not rounded away

Salbutamol 100 mcg · as needed · 200 doses
  days of supply:  unknown
  reason:          taken as needed, so how long it lasts depends on how often
                   the patient needs it — this tool will not guess a run-out date
```

Two strengths of the same molecule are **two supplies on two clocks**. A patient stepped up from 5 mg to 10 mg has forty-four tablets in the house and two run-out dates; pooling them and dividing by one daily dose would produce a single confident date that is wrong for both.

## Who it's for

Independent pharmacies and drugstores in **India** and the **Philippines** — the single-counter shop where the person who dispenses is also the person who would make the call. It is built around maintenance medicine: hypertension, diabetes, thyroid, lipids, anything taken every day for years.

## Scope: it tracks supply only

**This is a supply-timing register. It is not medical advice and it is not a dispensing system.** It knows how many tablets you handed over and how often they are taken. That is all it knows, and every message it prepares is held to it.

A prepared message **never** tells a patient to keep taking anything or not to stop, **never** states or suggests a dose, **never** says the pharmacy has reserved or will dispense anything, and **never** names a condition. It says one thing: our record says the supply we gave you runs to about this date, and we are here if you want more. It also says plainly that it is not the place for a health question, and how to stop the messages. That is a list of phrases checked in code — and your own closing line is checked against the same list, so a line reading "please keep taking your tablets" is refused at the form.

**Whether a medicine may be dispensed at all is your responsibility as the pharmacist.** This tool ships no drug schedule, classifies nothing, checks nothing, and will never nudge anyone towards handing something over without a prescription where one is required. The only thing it carries is a tick box you set yourself, and all it does is add *"please bring your prescription, as this item needs one"* to the reminder.

## The named rules

| What it bears on | Instrument |
| --- | --- |
| A pharmacy's repeat list is personal data; notice to the person, consent that is free, specific, informed, unconditional and unambiguous by clear affirmative action, withdrawal as easy as giving, and erasure | **Digital Personal Data Protection Act, 2023** (India) |
| Medical records and physical or mental health condition classified as sensitive personal data | **Information Technology (Reasonable Security Practices and Procedures and Sensitive Personal Data or Information) Rules, 2011**, under the Information Technology Act, 2000 (India) |
| Sensitive personal information **includes information about an individual's health** | **Data Privacy Act of 2012 (Republic Act No. 10173), s. 3** (Philippines) |
| Criteria for lawful processing of personal information | **RA 10173, s. 12** |
| Processing of sensitive personal information prohibited except in listed cases — the first being consent given **prior to** processing, specific to the purpose | **RA 10173, s. 13** |
| Consent evidenced by written, electronic or recorded means; the National Privacy Commission administers the Act and its IRR | **RA 10173** and its Implementing Rules and Regulations |
| Which medicines are prescription-only, and the Schedule H1 register of prescriber, patient, drug and quantity kept for three years | **Drugs and Cosmetics Act, 1940** and **Drugs and Cosmetics Rules, 1945**, Schedules H, H1 and X (India) — *this tool implements none of it* |
| Prescription requirements and pharmacy practice | **FDA Act of 2009 (RA 9711)**, **Philippine Pharmacy Act (RA 10918)**, **Generics Act of 1988 (RA 6675)** — *this tool implements none of it* |

Note that the DPDP Act does **not** carve out a separate "sensitive" category — health data is personal data and the same obligations apply. How the DPDP Act and the older 2011 SPDI Rules fit together depends on what has been brought into force and what has been superseded, and that has been moving: **check the current position** rather than taking a date from this file. No section number, rate, threshold or deadline beyond those named above is asserted anywhere in this repository.

### What the tool does about consent

- **No recorded consent, no prepared reminder.** The patient still appears on the worklist — their medicine really does run out — but with no drafted message and no link, and the row says which it is.
- **Consent is recorded per channel.** Agreeing to a phone call is not agreeing to a WhatsApp message.
- **The notice date is recorded separately from the consent date**, because consent without notice is not consent.
- **Withdrawal stops everything from that date** and offers erasure.
- **Erase really erases**: the patient record, every fill under it and every reminder record, out of the file.
- **This tool does not write your consent wording.** The words that satisfy a statute are not something a tool can hand out. It records *how* you took consent and where that record is kept, in your own words.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o chronic-refill-reminder .
./chronic-refill-reminder

# or run it straight from the source directory
go run .

# choose a different port or data file
./chronic-refill-reminder -addr 127.0.0.1:8137 -data ~/pharmacy/refills.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./chronic-refill-reminder-data.json` | Path to the local data file. |

Run the tests with `go test ./...`.

Start on **Settings & data**: put in your pharmacy's name, which appears in every message, and set the reminder lead. Then add a patient with their consent, and record a sale.

## Where your data is stored, and who can read it

In the single JSON file named by `-data`, holding your patients, their consent, what you dispensed and when, and what you recorded about each reminder. The path is printed when the tool starts and shown in the interface.

It is written with **owner-only permissions (mode 0600)** and written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had.

**Who can read it is exactly this:**

1. **The user account that runs the tool** on this machine.
2. **Anyone with administrator or root access** to this machine.
3. **Anyone who can read a backup or copy of that file** — including a cloud-sync folder, a shared drive or a USB stick you put it on.

That is the whole list. Nobody else, and nothing over a network. Back it up by copying that one file, and think about where the copy goes.

Also:

- **There is no diagnosis field anywhere in this tool.** Counting tablets against a dose does not need one, and a field that is not collected cannot be leaked, logged, exported by mistake or asked for by anybody.
- **Nothing this tool prints names a patient or a medicine.** The terminal output is the address, the data file path and a line saying nothing is sent anywhere. There is no request log, because every useful URL in the tool carries somebody's reference in it. Outside the interface a patient is referred to by their register reference — `p7`, not their name.
- **The CSV export has a fixed filename**, `refill-worklist.csv`, carrying no patient name and no medicine name. A filename travels further than a file does. The rows inside *do* carry names, because a call list without them is useless — which is exactly why the file is yours to look after once you have saved it.
- **No outbound network call of any kind**: no account, no telemetry, no analytics, no update check, no third-party script or font, no messaging gateway. The `wa.me` and `sms:` links are addresses in a page that you click; the tool never follows one.

## Figures used

A refill reminder is a commercial courtesy, not a statutory obligation, and **no authority in either market publishes a lead time for one**. Every figure is this tool's own starting point, editable in the interface, and the arithmetic follows your figure once you have set it.

| Figure | Value used | Basis |
| --- | --- | --- |
| Reminder lead | 7 days before run-out | This tool's own convention |
| Planning horizon | a further 14 days | This tool's own convention |
| Overdue grace | 30 days, then counted as lapsed | This tool's own convention |
| Loyalty — flat award | 10 points a fill | Arbitrary; yours to change |
| Loyalty — spend | 1 point per whole rupee or peso | Arbitrary; yours to change |
| Loyalty — on-time bonus | 20 points | Arbitrary; yours to change |
| Dialling codes | 91 (India), 63 (Philippines) | For a local number written without one; a trunk zero is dropped |
| Fees, prices, rates | **none shipped** | The price of a fill is what you charged |
| Drug schedules, classifications, doses, interactions | **none shipped, anywhere** | Not this tool's job |

Money is held in **integer minor units** — paise and centavos — and parsed from the digits as text rather than through a float, so a price cannot drift by a fraction of a paisa however many fills a patient has. Loyalty points are **whole numbers** and nothing divides them; the paise or centavos of a fill earn nothing rather than a fraction of a point.

Quantities and doses are held in **thousandths of a unit**, which makes halves, quarters, eighths and tenths exact. One third of a tablet is not exactly representable and is rounded to the nearest thousandth — no scored tablet breaks into three, so this has never come up in practice, but it is written down rather than left as a surprise.

## Scope and accuracy — what it does *not* do

- **It knows only what you typed in.** A sale you did not record cannot appear, a quantity typed wrongly stays wrong, and a patient who also gets tablets elsewhere will run out on a date this tool cannot see.
- **A run-out date is an estimate of when a supply is exhausted *if it is taken as recorded*.** Nothing here observes whether it is, and nothing here should be read as a statement about whether a patient is taking their medicine.
- **It will not guess.** As-needed medicine, a missing quantity or an incomplete regimen is reported as unknown, with the reason, and with no date. That is the point: a wrongly confident run-out date is the defect this tool exists to not have.
- **It sends nothing.** Not a message, not a reminder, not a statistic. A reminder is never shown as sent unless a person ticked to say they sent it.
- **It gives no medical advice**, states no dose to any patient, holds no drug information, and makes no judgement about whether anything may be dispensed.
- **It is not a prescription record.** The Schedule H1 register in India is a separate statutory record and this is not it.
- **It is not a dispensing, inventory, billing or accounting system**, and it is connected to no pharmacy chain, insurer, government system or messaging provider.
- **The UI offers two regimen steps**, which covers a maintenance dose and one change in front of it. The underlying package takes up to eight; a longer taper would need the data file edited by hand.

Confirm every obligation that applies to you — data protection, prescription requirements, record keeping, and what you may put in a message to a patient — with your own regulator and your own professional body before you act on anything here.

MIT licensed.
