-- Store each row's capacity so showtimes can represent irregular hall layouts.
ALTER TABLE cinema.showtimes
    ADD COLUMN IF NOT EXISTS row_seat_counts INTEGER[];

UPDATE cinema.showtimes
   SET row_seat_counts = ARRAY(
       SELECT seats_per_row
         FROM generate_series(1, seat_rows)
   )
 WHERE row_seat_counts IS NULL;

ALTER TABLE cinema.showtimes
    ALTER COLUMN row_seat_counts SET NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
          FROM pg_constraint
         WHERE conname = 'showtimes_row_seat_counts_length_check'
           AND conrelid = 'cinema.showtimes'::regclass
    ) THEN
        ALTER TABLE cinema.showtimes
            ADD CONSTRAINT showtimes_row_seat_counts_length_check
            CHECK (COALESCE(array_length(row_seat_counts, 1), 0) BETWEEN 1 AND 26);
    END IF;
END
$$;
