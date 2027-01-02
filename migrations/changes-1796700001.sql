-- +migrate Up
-- Older applications can still write profile contacts during a rolling upgrade.
-- +migrate StatementBegin
CREATE FUNCTION preserve_enrolled_factor_contact() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.two_factor_enabled_at IS NOT NULL THEN
        IF OLD.two_factor_method = 'email' THEN
            NEW.email := OLD.email;
        ELSIF OLD.two_factor_method = 'sms' THEN
            NEW.phone := OLD.phone;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +migrate StatementEnd

CREATE TRIGGER preserve_enrolled_factor_contact
BEFORE UPDATE OF email, phone ON users
FOR EACH ROW EXECUTE FUNCTION preserve_enrolled_factor_contact();

-- +migrate Down
DROP TRIGGER preserve_enrolled_factor_contact ON users;
DROP FUNCTION preserve_enrolled_factor_contact();
