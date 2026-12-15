/* Chronic Refill Reminder — the local interface.
 *
 * Every rule lives in the Go package behind /api: the days-of-supply
 * arithmetic, the consent gate, the message wording, the points. This file
 * reads the answers and draws them. It works nothing out for itself, so there
 * is no second copy of the run-out rule, the quantity parser or the forbidden
 * wording to drift out of step with the one that is tested. Quantities and
 * prices go to the server as the text the field holds and come back as
 * integers.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a patient's name or a note is whatever the pharmacist typed, and it goes into
 * the page as text and never as markup.
 *
 * Nothing here contacts anything but this tool. The wa.me and sms: links are
 * href values the pharmacist clicks; this page never follows one itself. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  // fmtQty prints thousandths of a unit. This is formatting, not arithmetic:
  // every figure it prints was worked out by the Go package.
  function fmtQty(milli) {
    if (!milli) return "0";
    var text = (milli / 1000).toFixed(3);
    return text.replace(/0+$/, "").replace(/\.$/, "");
  }

  function fillSelect(select, options, keepValue) {
    var previous = keepValue ? select.value : null;
    clear(select);
    options.forEach(function (option) {
      var node = el("option", null, option[1]);
      node.value = option[0];
      select.appendChild(node);
    });
    if (previous !== null) select.value = previous;
  }

  function num(id) {
    var value = byId(id).value;
    if (value === "") return 0;
    var parsed = Number(value);
    return isFinite(parsed) ? Math.trunc(parsed) : 0;
  }

  /* ---------- state the page keeps ---------- */

  var state = null;      // the last /api/state payload
  var editingPatient = "";
  var lastWorklist = null;

  function asOf() { return byId("asof").value || undefined; }

  function marketOf(code) {
    if (!state) return null;
    for (var i = 0; i < state.markets.length; i++) {
      if (state.markets[i].code === code) return state.markets[i];
    }
    return null;
  }

  function patientById(id) {
    if (!state) return null;
    for (var i = 0; i < state.patients.length; i++) {
      if (state.patients[i].id === id) return state.patients[i];
    }
    return null;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (name === "calc") runCalc();
    if (name === "sale") previewSale();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- the worklist ---------- */

  function countBox(value, label, tone) {
    var box = el("div", "c " + (tone || ""));
    box.appendChild(el("div", "n", value));
    box.appendChild(el("div", "l", label));
    return box;
  }

  function drawCounts(counts) {
    var host = byId("counts");
    clear(host);
    host.appendChild(countBox(counts.overdue, "ran out", "red"));
    host.appendChild(countBox(counts.due, "due now", "red"));
    host.appendChild(countBox(counts.soon, "soon", "amber"));
    host.appendChild(countBox(counts.ok, "have time", "green"));
    host.appendChild(countBox(counts.lapsed, "lapsed", "grey"));
    host.appendChild(countBox(counts.unknown, "no date", "grey"));
    host.appendChild(countBox(counts.sent, "marked sent", "green"));
  }

  function chip(status) {
    return el("span", "chip " + status.colour, status.label);
  }

  // drawCall builds one card: who, what, when, the drafted message, the links
  // the pharmacist sends it with, and the prepared/sent state.
  function drawCall(row) {
    var card = el("div", "call " + (row.handled === "sent" ? "done" : row.status.colour));

    var head = el("div", "head");
    head.appendChild(el("span", "who2", row.patientName));
    head.appendChild(chip(row.status));
    head.appendChild(el("span", "what2", row.item.molecule + (row.item.strength ? " " + row.item.strength : "")));
    if (row.rxRequired) head.appendChild(el("span", "chip flag", "needs a prescription"));
    if (row.partial) head.appendChild(el("span", "chip amber", fmtQty(row.balanceMilli) + " still owed"));
    card.appendChild(head);

    var meta = "Runs out " + row.runsOutOn + " · " + row.supply.days + " days from " +
      row.supply.startOn + " · last dispensed " + row.dispensedOn;
    if (row.supply.partialFinalDay) {
      meta += " · " + fmtQty(row.supply.remainderMilli) + " left over, less than a day's dose";
    }
    if (row.gapDays > 0) meta += " · was without it for " + row.gapDays + " days before that fill";
    card.appendChild(el("p", "meta", meta));

    if (row.consentNote) {
      card.appendChild(el("p", "blocked", "No reminder prepared: " + row.consentNote));
    } else if (row.draft.blocked) {
      card.appendChild(el("p", "blocked", row.draft.blocked));
    }
    if (row.draft.text && !row.consentNote) {
      card.appendChild(el("p", "msg", row.draft.text));
    }

    var acts = el("div", "acts2");
    if (row.draft.whatsAppUrl) acts.appendChild(link("Open in WhatsApp", row.draft.whatsAppUrl, "send"));
    if (row.draft.smsUrl) acts.appendChild(link("Open in Messages", row.draft.smsUrl, "send"));
    if (row.draft.telUrl) acts.appendChild(link("Call " + row.draft.phone, row.draft.telUrl));
    if (row.draft.text && !row.consentNote) {
      var copy = el("button", null, "Copy the text");
      copy.type = "button";
      copy.addEventListener("click", function () {
        if (!navigator.clipboard) { flash("This browser will not copy for us — select the text above.", "bad"); return; }
        navigator.clipboard.writeText(row.draft.text).then(function () {
          flash("Copied. Nothing has been sent.", "ok");
        }, function () { flash("Could not copy — select the text above.", "bad"); });
      });
      acts.appendChild(copy);

      var prepared = el("button", null, row.handled === "nothing" ? "Mark prepared" : "Prepared");
      prepared.type = "button";
      prepared.disabled = row.handled !== "nothing";
      prepared.addEventListener("click", function () { mark(row, false); });
      acts.appendChild(prepared);
    }

    var sent = el("button", null, "I sent it");
    sent.type = "button";
    sent.disabled = row.handled === "sent";
    sent.addEventListener("click", function () { mark(row, true); });
    acts.appendChild(sent);

    if (row.handled !== "nothing") {
      var undo = el("button", "danger", "Clear");
      undo.type = "button";
      undo.addEventListener("click", function () {
        api("DELETE", "api/outreach" + query({
          patientId: row.patientId, itemKey: row.itemKey, runsOutOn: row.runsOutOn
        })).then(refresh).then(function () { flash("Cleared.", "ok"); }).catch(fail);
      });
      acts.appendChild(undo);
    }

    var label = "nothing recorded";
    if (row.handled === "prepared") label = "prepared " + row.preparedOn + " — not sent";
    if (row.handled === "sent") label = "you marked it sent " + row.sentOn + (row.sentVia ? " by " + row.sentVia : "");
    acts.appendChild(el("span", "state " + row.handled, label));

    card.appendChild(acts);
    return card;
  }

  function link(text, href, className) {
    var node = el("a", className, text);
    node.href = href;
    node.rel = "noreferrer noopener";
    node.target = "_blank";
    return node;
  }

  // mark records what the pharmacist did. The tool records "prepared" of its
  // own accord; "sent" is only ever this button, because nothing here sends.
  function mark(row, didSend) {
    var today = state ? state.today : "";
    var body = {
      patientId: row.patientId,
      itemKey: row.itemKey,
      runsOutOn: row.runsOutOn,
      preparedOn: row.preparedOn || asOf() || today,
      sentOn: didSend ? (asOf() || today) : (row.sentOn || ""),
      via: didSend ? (row.draft.whatsAppUrl ? "whatsapp" : (row.draft.smsUrl ? "sms" : "call")) : (row.sentVia || ""),
      note: ""
    };
    api("PUT", "api/outreach", body)
      .then(refresh)
      .then(function () { flash(didSend ? "Recorded as sent by you." : "Recorded as prepared. Nothing has been sent.", "ok"); })
      .catch(fail);
  }

  function drawWorklist(list) {
    lastWorklist = list;
    drawCounts(list.counts);

    var calling = byId("calling");
    clear(calling);
    (list.calling || []).forEach(function (row) { calling.appendChild(drawCall(row)); });
    byId("calling-empty").hidden = (list.calling || []).length > 0;

    var body = byId("board").querySelector("tbody");
    clear(body);
    (list.rows || []).forEach(function (row) {
      var tr = el("tr");
      tr.appendChild(cell(chip(row.status)));
      tr.appendChild(el("td", null, row.patientName));
      var what = el("td");
      what.appendChild(document.createTextNode(row.item.molecule + (row.item.strength ? " " + row.item.strength : "")));
      if (row.item.brand) what.appendChild(el("span", "sub2", row.item.brand));
      tr.appendChild(what);
      tr.appendChild(el("td", null, row.regimen));
      tr.appendChild(el("td", "mono", row.dispensedOn));
      tr.appendChild(el("td", "num", row.supply.days));
      tr.appendChild(el("td", "mono", row.runsOutOn));
      tr.appendChild(el("td", null, row.handled === "nothing" ? "—" : row.handled));
      body.appendChild(tr);
    });
    byId("board-empty").hidden = (list.rows || []).length > 0;

    var unknowns = byId("unknowns");
    clear(unknowns);
    (list.unknowns || []).forEach(function (unknown) {
      var card = el("div", "unk");
      card.appendChild(el("div", "head", unknown.patientName + " — " +
        unknown.item.molecule + (unknown.item.strength ? " " + unknown.item.strength : "")));
      card.appendChild(el("p", "why", unknown.regimen + " · dispensed " + unknown.dispensedOn));
      card.appendChild(el("p", "why", "No run-out date: " + unknown.reason));
      unknowns.appendChild(card);
    });
    byId("unknowns-empty").hidden = (list.unknowns || []).length > 0;
  }

  function cell(node) {
    var td = el("td");
    td.appendChild(node);
    return td;
  }

  function loadWorklist() {
    return api("GET", "api/worklist" + query({ asOf: asOf() })).then(drawWorklist);
  }

  /* ---------- recording a sale ---------- */

  function regimenFromForm(prefix) {
    if (byId(prefix + "-prn").checked) {
      return { asNeeded: true, steps: [], note: prefix === "s" ? byId("s-prn-note").value : "" };
    }
    return {
      asNeeded: false,
      note: "",
      steps: [
        { dose: byId(prefix + "-dose1").value, timesPerDay: num(prefix + "-times1"), days: num(prefix + "-days1") },
        { dose: byId(prefix + "-dose2").value, timesPerDay: num(prefix + "-times2"), days: 0 }
      ]
    };
  }

  function previewSale() {
    var quantity = byId("s-qty").value;
    var startOn = byId("s-start").value || byId("s-dispensed").value;
    if (!quantity || !startOn) {
      byId("s-preview-v").textContent = "—";
      byId("s-preview-sub").textContent = "Fill in the quantity and the dispensing date to see the run-out date.";
      return;
    }
    api("POST", "api/supply", {
      regimen: regimenFromForm("s"),
      quantity: quantity,
      startOn: startOn,
      unit: byId("s-unit").value
    }).then(function (out) {
      if (!out.supply.known) {
        byId("s-preview-v").textContent = "unknown";
        byId("s-preview-sub").textContent = out.supply.reason;
        return;
      }
      byId("s-preview-v").textContent = out.supply.days;
      byId("s-preview-sub").textContent = out.explain;
    }).catch(function (err) {
      byId("s-preview-v").textContent = "—";
      byId("s-preview-sub").textContent = err.message || String(err);
    });
  }

  function saveSale() {
    var body = {
      patientId: byId("s-patient").value,
      item: {
        molecule: byId("s-molecule").value,
        strength: byId("s-strength").value,
        unit: byId("s-unit").value,
        brand: byId("s-brand").value
      },
      regimen: regimenFromForm("s"),
      dispensedOn: byId("s-dispensed").value,
      startOn: byId("s-start").value,
      quantity: byId("s-qty").value,
      prescribed: byId("s-prescribed").value,
      price: byId("s-price").value,
      rxRequired: byId("s-rx").checked,
      prescriber: byId("s-prescriber").value,
      note: byId("s-note").value
    };
    api("PUT", "api/fill", body).then(function () {
      flash("Recorded. The reminder appears on the worklist once the run-out date is inside your reminder lead.", "ok");
      clearSale(true);
      return refresh();
    }).catch(fail);
  }

  function clearSale(keepPatient) {
    ["s-molecule", "s-strength", "s-brand", "s-prescriber", "s-qty", "s-prescribed",
      "s-price", "s-note", "s-prn-note", "s-dose1", "s-times1", "s-days1", "s-start"].forEach(function (id) {
      byId(id).value = "";
    });
    byId("s-dose2").value = "1";
    byId("s-times2").value = "1";
    byId("s-rx").checked = false;
    byId("s-prn").checked = false;
    if (!keepPatient) byId("s-patient").selectedIndex = 0;
    if (state) byId("s-dispensed").value = state.today;
    togglePRN();
    previewSale();
  }

  function togglePRN() {
    var on = byId("s-prn").checked;
    byId("s-prn-note-field").hidden = !on;
    byId("s-schedule").hidden = on;
    byId("c-schedule").hidden = byId("c-prn").checked;
  }

  /* ---------- the calculator ---------- */

  // calcSeq makes the calculator ignore an answer that arrives after a later
  // question. Without it, typing quickly appends the legs of several answers to
  // the same table and the working stops matching the figure above it.
  var calcSeq = 0;

  function runCalc() {
    var quantity = byId("c-qty").value;
    var startOn = byId("c-start").value;
    var body = byId("c-legs").querySelector("tbody");
    var mine = ++calcSeq;
    if (!quantity || !startOn) {
      clear(body);
      byId("c-v").textContent = "—";
      byId("c-sub").textContent = "Fill in a quantity and a start date.";
      return;
    }
    api("POST", "api/supply", {
      regimen: regimenFromForm("c"),
      quantity: quantity,
      startOn: startOn,
      unit: byId("c-unit").value
    }).then(function (out) {
      if (mine !== calcSeq) return;
      clear(body);
      if (!out.supply.known) {
        byId("c-v").textContent = "unknown";
        byId("c-sub").textContent = out.supply.reason;
        return;
      }
      byId("c-v").textContent = out.supply.days;
      byId("c-sub").textContent = out.regimen + " — " + out.explain;
      (out.supply.legs || []).forEach(function (leg) {
        var tr = el("tr");
        tr.appendChild(el("td", "mono", leg.from));
        tr.appendChild(el("td", "mono", leg.to));
        tr.appendChild(el("td", "num", leg.days));
        tr.appendChild(el("td", "num", fmtQty(leg.dailyMilli)));
        body.appendChild(tr);
      });
    }).catch(function (err) {
      if (mine !== calcSeq) return;
      clear(body);
      byId("c-v").textContent = "—";
      byId("c-sub").textContent = err.message || String(err);
    });
  }

  /* ---------- patients ---------- */

  function drawPatients() {
    var body = byId("patients").querySelector("tbody");
    clear(body);
    state.patients.forEach(function (patient) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", patient.id));
      tr.appendChild(el("td", null, patient.name));
      tr.appendChild(el("td", "mono", patient.phone || "—"));
      var consent = el("td");
      if (patient.consentNote) {
        consent.appendChild(el("span", "chip amber", "no"));
        consent.appendChild(el("span", "sub2", patient.consentNote));
      } else {
        consent.appendChild(el("span", "chip green", "yes"));
        consent.appendChild(el("span", "sub2", (patient.consent.channels || []).join(", ")));
      }
      tr.appendChild(consent);
      tr.appendChild(el("td", "num", patient.supplies));
      tr.appendChild(el("td", "num", patient.points));

      var acts = el("td", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { show("patients"); loadPatient(patient.id); });
      acts.appendChild(edit);
      var erase = el("button", "danger", "Erase");
      erase.type = "button";
      erase.addEventListener("click", function () {
        if (!window.confirm("Erase " + patient.name + ", every fill recorded for them and every reminder record? This cannot be undone.")) return;
        api("DELETE", "api/patient" + query({ id: patient.id })).then(function (out) {
          flash("Erased, with " + out.fillsRemoved + " fill(s).", "ok");
          if (editingPatient === patient.id) newPatient();
          return refresh();
        }).catch(fail);
      });
      acts.appendChild(erase);
      tr.appendChild(acts);
      body.appendChild(tr);
    });
    byId("patients-empty").hidden = state.patients.length > 0;
  }

  function drawChannelToggles() {
    var host = byId("p-channels");
    clear(host);
    state.channels.forEach(function (channel) {
      var label = el("label");
      var box = el("input");
      box.type = "checkbox";
      box.value = channel.code;
      box.setAttribute("data-channel", channel.code);
      label.appendChild(box);
      label.appendChild(document.createTextNode(channel.label));
      host.appendChild(label);
    });
  }

  function selectedChannels() {
    return Array.prototype.slice.call(document.querySelectorAll("#p-channels input:checked"))
      .map(function (box) { return box.value; });
  }

  function newPatient() {
    editingPatient = "";
    byId("p-heading").textContent = "Add a patient";
    ["p-name", "p-phone", "p-note", "p-evidence", "p-given-on", "p-notice-on", "p-withdrawn"].forEach(function (id) {
      byId(id).value = "";
    });
    byId("p-given").checked = false;
    Array.prototype.slice.call(document.querySelectorAll("#p-channels input")).forEach(function (box) {
      box.checked = false;
    });
    if (state) byId("p-market").value = state.pharmacy.market;
    clear(byId("p-detail"));
    drawLaw();
  }

  function loadPatient(id) {
    var patient = patientById(id);
    if (!patient) return;
    editingPatient = id;
    byId("p-heading").textContent = "Editing " + patient.name + " (" + patient.id + ")";
    byId("p-name").value = patient.name;
    byId("p-phone").value = patient.phone || "";
    byId("p-note").value = patient.note || "";
    byId("p-market").value = patient.market;
    byId("p-given").checked = !!patient.consent.given;
    byId("p-given-on").value = patient.consent.givenOn || "";
    byId("p-notice-on").value = patient.consent.noticeGivenOn || "";
    byId("p-withdrawn").value = patient.consent.withdrawnOn || "";
    byId("p-evidence").value = patient.consent.evidence || "";
    var channels = patient.consent.channels || [];
    Array.prototype.slice.call(document.querySelectorAll("#p-channels input")).forEach(function (box) {
      box.checked = channels.indexOf(box.value) >= 0;
    });
    drawLaw();
    return api("GET", "api/patient" + query({ id: id, asOf: asOf() })).then(drawPatientDetail).catch(fail);
  }

  function drawPatientDetail(detail) {
    var host = byId("p-detail");
    clear(host);
    var card = el("div", "pdetail");
    card.appendChild(el("h4", null, detail.patient.name + " — " + detail.ref));
    card.appendChild(el("p", "hint", "Kept under the " + detail.law +
      ". Points balance " + detail.points + "."));

    card.appendChild(el("h5", null, "Supplies"));
    if (!detail.supplies.length) card.appendChild(el("p", "hint", "Nothing recorded yet."));
    detail.supplies.forEach(function (group) {
      var head = el("div", "line");
      head.appendChild(document.createTextNode(group.item.molecule +
        (group.item.strength ? " " + group.item.strength : "") + " · " + group.item.unit));
      group.rows.forEach(function (row) {
        var line = row.supply.known
          ? row.dispensedOn + ": " + row.supply.days + " days from " + row.supply.startOn +
            ", runs out " + row.supply.runsOutOn
          : row.dispensedOn + ": no run-out date — " + row.supply.reason;
        if (row.stacked) line += " (stacked behind the previous supply)";
        if (row.gapDays > 0) line += " (" + row.gapDays + " days without it first)";
        head.appendChild(el("span", "d", line));
      });
      card.appendChild(head);
    });

    card.appendChild(el("h5", null, "Fills"));
    detail.fills.forEach(function (fill) {
      var line = el("div", "line");
      line.appendChild(document.createTextNode(fill.dispensedOn + " · " +
        fill.item.molecule + " " + fill.item.strength + " · " + fmtQty(fill.quantityMilli)));
      var detailText = "reference " + fill.id;
      if (fill.prescribedMilli > fill.quantityMilli) {
        detailText += " · part fill, " + fmtQty(fill.prescribedMilli - fill.quantityMilli) + " still owed";
      }
      if (fill.rxRequired) detailText += " · needs a prescription";
      line.appendChild(el("span", "d", detailText));
      var remove = el("button", "danger", "Delete this fill");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "api/fill" + query({ id: fill.id })).then(function () {
          flash("Fill deleted.", "ok");
          return refresh().then(function () { return loadPatient(detail.patient.id); });
        }).catch(fail);
      });
      line.appendChild(remove);
      card.appendChild(line);
    });

    if (detail.ledger.length) {
      card.appendChild(el("h5", null, "Points"));
      detail.ledger.forEach(function (row) {
        var line = el("div", "line");
        line.appendChild(document.createTextNode(row.dispensedOn + " · " + row.item + " · +" +
          row.award.total + " points, balance " + row.balance));
        line.appendChild(el("span", "d", row.award.base + " for the fill, " + row.award.spend +
          " on spend, " + row.award.onTime + " on-time bonus"));
        card.appendChild(line);
      });
    }

    host.appendChild(card);
  }

  function savePatient() {
    var body = {
      id: editingPatient,
      name: byId("p-name").value,
      phone: byId("p-phone").value,
      market: byId("p-market").value,
      note: byId("p-note").value,
      consent: {
        given: byId("p-given").checked,
        givenOn: byId("p-given-on").value,
        noticeGivenOn: byId("p-notice-on").value,
        withdrawnOn: byId("p-withdrawn").value,
        channels: selectedChannels(),
        evidence: byId("p-evidence").value
      }
    };
    api("PUT", "api/patient", body).then(function (saved) {
      flash("Saved " + saved.name + " (" + saved.id + ").", "ok");
      editingPatient = saved.id;
      return refresh().then(function () { return loadPatient(saved.id); });
    }).catch(fail);
  }

  function drawLaw() {
    var market = marketOf(byId("p-market").value);
    byId("p-law").textContent = market ?
      (market.code === "PH" ? "Data Privacy Act of 2012 (Republic Act No. 10173)"
        : "Digital Personal Data Protection Act, 2023") : "";
  }

  /* ---------- settings ---------- */

  function drawSettings() {
    byId("d-name").value = state.pharmacy.name || "";
    byId("d-market").value = state.pharmacy.market;
    byId("d-phone").value = state.pharmacy.phone || "";
    byId("d-lead").value = state.settings.leadDays;
    byId("d-horizon").value = state.settings.horizonDays;
    byId("d-grace").value = state.settings.overdueGraceDays;
    byId("d-points-in-msg").checked = !!state.settings.showPoints;
    byId("d-extra").value = state.settings.extra || "";
    byId("d-loyalty-on").checked = !!state.settings.loyalty.enabled;
    byId("d-per-fill").value = state.settings.loyalty.pointsPerFill;
    byId("d-per-unit").value = state.settings.loyalty.pointsPerUnit;
    byId("d-ontime").value = state.settings.loyalty.onTimeBonus;
    byId("d-per-unit-cur").textContent = state.pharmacy.market === "PH" ? "peso" : "rupee";
    byId("s-price-hint").textContent = state.pharmacy.market === "PH"
      ? "stored in whole centavos" : "stored in whole paise";
    Array.prototype.slice.call(document.querySelectorAll("#d-style button")).forEach(function (button) {
      button.setAttribute("aria-pressed",
        button.getAttribute("data-style") === state.settings.style ? "true" : "false");
    });
    drawMessagePreview();
  }

  function currentStyle() {
    var pressed = document.querySelector("#d-style button[aria-pressed=true]");
    return pressed ? pressed.getAttribute("data-style") : "discreet";
  }

  // drawMessagePreview shows a real draft from the worklist where there is one,
  // so what the pharmacy sees in settings is a message the tool actually wrote
  // rather than a mock-up of one.
  function drawMessagePreview() {
    var sample = "";
    if (lastWorklist && lastWorklist.rows) {
      for (var i = 0; i < lastWorklist.rows.length; i++) {
        if (lastWorklist.rows[i].draft && lastWorklist.rows[i].draft.text) {
          sample = lastWorklist.rows[i].draft.text;
          break;
        }
      }
    }
    byId("d-preview").textContent = sample ||
      "Record a sale for a consenting patient and the drafted message appears here. Nothing is ever sent by this tool.";
  }

  function saveSettings() {
    var body = {
      pharmacy: {
        name: byId("d-name").value,
        market: byId("d-market").value,
        phone: byId("d-phone").value
      },
      settings: {
        leadDays: num("d-lead"),
        horizonDays: num("d-horizon"),
        overdueGraceDays: num("d-grace"),
        style: currentStyle(),
        showPoints: byId("d-points-in-msg").checked,
        extra: byId("d-extra").value,
        loyalty: {
          enabled: byId("d-loyalty-on").checked,
          pointsPerFill: num("d-per-fill"),
          pointsPerUnit: num("d-per-unit"),
          onTimeBonus: num("d-ontime")
        }
      }
    };
    api("PUT", "api/settings", body).then(function (fresh) {
      state = fresh;
      drawEverythingFromState();
      flash("Settings saved.", "ok");
      return loadWorklist().then(drawMessagePreview);
    }).catch(fail);
  }

  /* ---------- wiring ---------- */

  function drawEverythingFromState() {
    byId("data-file").textContent = state.dataFile.split("/").pop();
    byId("data-file").title = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;

    var markets = state.markets.map(function (m) { return [m.code, m.label]; });
    fillSelect(byId("p-market"), markets, true);
    fillSelect(byId("d-market"), markets, true);
    var units = state.units.map(function (u) { return [u.code, u.label]; });
    fillSelect(byId("s-unit"), units, true);
    fillSelect(byId("c-unit"), units, true);

    var patients = state.patients.map(function (p) { return [p.id, p.name + " (" + p.id + ")"]; });
    if (!patients.length) patients = [["", "add a patient first"]];
    fillSelect(byId("s-patient"), patients, true);

    if (!document.querySelector("#p-channels input")) drawChannelToggles();
    drawPatients();
    drawSettings();
    drawLaw();
  }

  function refresh() {
    return api("GET", "api/state").then(function (fresh) {
      state = fresh;
      drawEverythingFromState();
      return loadWorklist();
    });
  }

  byId("asof").addEventListener("change", function () {
    loadWorklist().catch(fail);
    if (editingPatient) loadPatient(editingPatient);
  });

  ["s-qty", "s-dose1", "s-times1", "s-days1", "s-dose2", "s-times2", "s-dispensed", "s-start", "s-unit"]
    .forEach(function (id) {
      byId(id).addEventListener("input", previewSale);
      byId(id).addEventListener("change", previewSale);
    });
  byId("s-prn").addEventListener("change", function () { togglePRN(); previewSale(); });
  byId("s-save").addEventListener("click", saveSale);
  byId("s-clear").addEventListener("click", function () { clearSale(false); });

  ["c-qty", "c-start", "c-unit", "c-dose1", "c-times1", "c-days1", "c-dose2", "c-times2"]
    .forEach(function (id) {
      byId(id).addEventListener("input", runCalc);
      byId(id).addEventListener("change", runCalc);
    });
  byId("c-prn").addEventListener("change", function () { togglePRN(); runCalc(); });

  byId("p-save").addEventListener("click", savePatient);
  byId("p-new").addEventListener("click", newPatient);
  byId("p-market").addEventListener("change", drawLaw);

  byId("d-save").addEventListener("click", saveSettings);
  Array.prototype.slice.call(document.querySelectorAll("#d-style button")).forEach(function (button) {
    button.addEventListener("click", function () {
      Array.prototype.slice.call(document.querySelectorAll("#d-style button")).forEach(function (other) {
        other.setAttribute("aria-pressed", other === button ? "true" : "false");
      });
    });
  });
  byId("d-export").addEventListener("click", function () {
    byId("d-export").href = "api/worklist.csv" + query({ asOf: asOf() });
  });

  api("GET", "api/state")
    .then(function (fresh) {
      state = fresh;
      byId("asof").value = fresh.today;
      byId("s-dispensed").value = fresh.today;
      byId("c-start").value = fresh.today;
      drawEverythingFromState();
      return loadWorklist().then(drawMessagePreview);
    })
    .catch(function (err) {
      flash("The tool could not be reached: " + (err.message || err), "bad");
    });
})();
