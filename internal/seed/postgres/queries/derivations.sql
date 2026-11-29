-- Auryx uses 995/750 for its asset labelled gold24. Both mazane variants use
-- the agreed 4.331802 multiplier and settle at multiples of 1000 rials.
INSERT INTO asset_derivations (asset_code,source_asset_code,multiplier,divisor,rounding_increment)
VALUES ('gold24','gold18','995','750',100),
       ('mazane18','gold18','4.331802','1',1000),
       ('mazane24','gold24','4.331802','1',1000)
ON CONFLICT (asset_code) DO NOTHING;
