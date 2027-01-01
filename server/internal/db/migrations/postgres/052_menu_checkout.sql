ALTER TABLE menu_venues ADD COLUMN checkout_config TEXT NOT NULL DEFAULT '';
ALTER TABLE menu_orders ADD COLUMN checkout_state TEXT NOT NULL DEFAULT '';
ALTER TABLE menu_order_items ADD COLUMN line_position INTEGER NOT NULL DEFAULT 0;
