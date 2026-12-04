"""The checks, by Rego package name."""

from fleet.checks import log_001, mon_050, trc_009

CHECKS = {"log_001": log_001, "mon_050": mon_050, "trc_009": trc_009}
