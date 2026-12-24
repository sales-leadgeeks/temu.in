-- Rupiah has no minor unit. The column was read into a float and rounded at
-- booking time; ROUND keeps every price equal to what customers were charged.
ALTER TABLE services ALTER COLUMN price TYPE BIGINT USING ROUND(price)::BIGINT;
