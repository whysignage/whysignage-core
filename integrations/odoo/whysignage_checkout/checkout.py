"""Odoo JSON-2 adapter. The local accountant retains control of posting."""
from odoo import api, fields, models
from odoo.exceptions import UserError


class AccountMove(models.Model):
    _inherit = "account.move"

    whysignage_key = fields.Char(copy=False, index=True, readonly=True)
    whysignage_accepted = fields.Boolean(string="Fiscal receipt confirmed", copy=False, groups="account.group_account_manager")
    _whysignage_unique = models.Constraint(
        "UNIQUE(company_id, whysignage_key)", "Duplicate WhySignage document"
    )

    @api.model
    def whysignage_document(self, message):
        company = self.env.company
        cfg = self.env["ir.config_parameter"].sudo()
        prefix = f"whysignage.{company.id}."
        venue = cfg.get_param(prefix + "venue")
        if (not venue or message.get("Venue") != venue
                or str(self.env.uid) != cfg.get_param(prefix + "user")
                or message.get("Operation") != "document"
                or message.get("Version") != 1
                or message.get("Country") != cfg.get_param(prefix + "country")
                or message.get("Currency") != company.currency_id.name):
            raise UserError("Unbound venue, user, currency or region")
        key = message["Key"]
        if not key or len(key) > 160:
            raise UserError("Invalid document ID")
        # Never turn a refund into a second sales invoice. The operator must
        # reverse the original document in the local accounting workflow.
        if any(p["Refunded"] for p in message["Payments"]):
            raise UserError("Reconcile credit note in accounting")
        move = self.search([("company_id", "=", company.id),
                            ("whysignage_key", "=", key)], limit=1)
        if not move:
            lines = []

            def line(code, name, qty, cents):
                product = self.env["product.product"].search([
                    ("default_code", "=", "WHY-" + code),
                    ("company_id", "in", [False, company.id])], limit=2)
                if len(product) != 1:
                    raise UserError("Map exactly one product for WHY-" + code)
                lines.append(fields.Command.create({
                    "product_id": product.id, "name": name,
                    "quantity": qty, "price_unit": cents / 100,
                }))

            for item in message["Lines"]:
                line(item["Product"], item["Name"], item["Quantity"], item["UnitCents"])
            if message["Service"]:
                line("SERVICE", "Service", 1, message["Service"])
            if message["Discount"]:
                line("DISCOUNT", "Discount", 1, -message["Discount"])
            tip = sum(p["Tip"] for p in message["Payments"])
            if tip:
                line("TIP", "Tip", 1, tip)
            move = self.create({
                "company_id": company.id, "move_type": "out_invoice",
                "whysignage_key": key, "ref": key,
                "invoice_origin": "WhySignage " + message["Order"],
                "invoice_line_ids": lines,
            })
        total = message["Total"] + sum(p["Tip"] for p in message["Payments"])
        if (move.currency_id != company.currency_id
                or move.currency_id.compare_amounts(move.amount_total, total / 100)):
            raise UserError("Check tax-inclusive product and discount mapping")
        # Posted alone is insufficient for jurisdictions requiring clearance.
        # A local user must confirm fiscal acceptance in the invoice view.
        issued = move.state == "posted" and move.sudo().whysignage_accepted
        return {"Key": key, "Currency": company.currency_id.name, "Amount": 0,
                "Status": "issued" if issued else "pending",
                "Reference": move.name if issued else ""}
