# SQL migrations

`000001_bootstrap.up.sql` is the proposed initial operational schema for the M1 slice. It has not been applied to any installation. `task validate:migrations` applies it to a disposable PostgreSQL 17 cluster under `/tmp`. A production migration runner remains an M1 decision; do not edit an applied migration, and add forward migrations instead.
