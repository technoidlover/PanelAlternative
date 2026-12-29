-- Native process outcomes must be cached with their actual terminal HTTP code.
ALTER TABLE plan_idempotency DROP CONSTRAINT plan_idempotency_status_check;
ALTER TABLE plan_idempotency ADD CONSTRAINT plan_idempotency_status_check CHECK(status BETWEEN 200 AND 599);
ALTER TABLE server_operations DROP CONSTRAINT server_operations_service_check;
ALTER TABLE server_operations ADD CONSTRAINT server_operations_service_check CHECK(service IN ('nginx','mariadb','postgresql','php83-fpm','postfix','dovecot','dns'));
