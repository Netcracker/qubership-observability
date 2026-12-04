import pathlib

lab = pathlib.Path(__file__).resolve().parent
f = lab / "src/qubership-open-telemetry-collector/charts/open-telemetry-collector/templates/deployment.yaml"
text = f.read_text()
a = '{{ template "otec.image" }}'
b = '{{ template "otec.image" . }}'
if a in text:
    f.write_text(text.replace(a, b, 1))
    print("patched", f)
else:
    print("already patched", f)
