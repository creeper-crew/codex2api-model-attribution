"""Add only the model attribution page, route, menu item and labels."""
import argparse
import json
from pathlib import Path


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--frontend", type=Path, required=True)
    args = parser.parse_args()
    src = args.frontend / "src"
    root = Path(__file__).resolve().parent.parent
    app_path, layout_path = src / "App.tsx", src / "components/Layout.tsx"
    app, layout = app_path.read_text(encoding="utf-8"), layout_path.read_text(encoding="utf-8")
    component = (root / "console/ModelAttribution.tsx").read_text(encoding="utf-8")
    destination = src / "pages/ModelAttribution.tsx"
    if destination.exists() and destination.read_text(encoding="utf-8") != component:
        raise SystemExit("An existing attribution page differs; review it before replacing.")
    if "const ModelAttribution =" not in app:
        needle = "const QualityTest = lazy(() => import('./pages/QualityTest'))"
        if app.count(needle) != 1:
            raise SystemExit("App imports changed; review the route integration.")
        app = app.replace(needle, needle + "\nconst ModelAttribution = lazy(() => import('./pages/ModelAttribution'))")
    if 'path="/model-attribution"' not in app:
        needle = '<Route path="/quality-test" element={<QualityTest />} />'
        if app.count(needle) != 1:
            raise SystemExit("App routes changed; review the route integration.")
        app = app.replace(needle, needle + '\n          <Route path="/model-attribution" element={<ModelAttribution />} />')
    if "to: '/model-attribution'" not in layout:
        needle = "  { to: '/quality-test', labelKey: 'nav.qualityTest', icon: <FlaskConical className=\"size-[18px]\" /> },"
        if layout.count(needle) != 1:
            raise SystemExit("Navigation changed; review the sidebar integration.")
        layout = layout.replace(needle, "  { to: '/model-attribution', labelKey: 'nav.modelAttribution', icon: <FlaskConical className=\"size-[18px]\" /> },\n" + needle)
    translations = []
    for code, label in (("zh", "模型归因"), ("zh-TW", "模型歸因"), ("en", "Model attribution")):
        path = src / f"locales/{code}.json"
        value = json.loads(path.read_text(encoding="utf-8"))
        value.setdefault("nav", {})["modelAttribution"] = label
        translations.append((path, json.dumps(value, ensure_ascii=False, indent=2) + "\n"))
    # Validate all expected source shapes before writing any source file.
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_text(component, encoding="utf-8")
    app_path.write_text(app, encoding="utf-8")
    layout_path.write_text(layout, encoding="utf-8")
    for path, text in translations:
        path.write_text(text, encoding="utf-8")
    print("Added model attribution page, sidebar route and translations. Build and publish this frontend using your existing process.")


if __name__ == "__main__":
    main()
