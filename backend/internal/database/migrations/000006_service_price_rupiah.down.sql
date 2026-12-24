-- Safe for every value the API accepts (at most 99,999,999).
ALTER TABLE services ALTER COLUMN price TYPE DECIMAL(10,2);
