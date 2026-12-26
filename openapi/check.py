"""Check the bundled API against the public methods of the Go package."""

import re
import subprocess
from pathlib import Path

import yaml
from openapi_spec_validator import validate


spec = yaml.safe_load(Path(__file__).with_name("openapi.yaml").read_text(encoding="utf-8"))
validate(spec)
docs = subprocess.check_output(["go", "doc", "-short", "Client"], encoding="utf-8")
methods = set(re.findall(r"^func \((?:\w+ )?\*Client\) (\w+)\(", docs, re.MULTILINE))
operations = set()
for path, item in spec["paths"].items():
    assert path.startswith("/api/v1/accounts"), path
    for verb, operation in item.items():
        if verb == "parameters":
            continue
        name = operation["operationId"]
        method = name[0].upper() + name[1:]
        assert method not in operations, name
        operations.add(method)
        assert operation["security"] == [{"PlatformPrincipal": []}], name
        keys = [p for p in operation.get("parameters", []) if p.get("name") == "Idempotency-Key"]
        if name in {"createInstance", "startTeamOrganizationBinding", "changeInstanceRetirement"}:
            assert verb == "post" and len(keys) == 1 and keys[0]["in"] == "header" and keys[0]["required"], name
        else:
            assert not keys, name
            assert verb == ("post" if name == "completeTeamOrganizationBinding" else "get"), name
assert operations and operations == methods, operations ^ methods
print(f"Verified {len(operations)} Go operations against API {spec['info']['version']}")
