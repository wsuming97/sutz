import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { RegionTabs } from "@/components/node/HomeFilterTabs";
import { HOME_ALL_REGION } from "@/utils/homeNodes";

describe("RegionTabs", () => {
  it("renders the leading All option with total count and active state", () => {
    const html = renderToStaticMarkup(
      <RegionTabs
        regions={[
          { code: "HK", count: 2 },
          { code: "SG", count: 3 },
          { code: "US", count: 5 },
        ]}
        selectedRegion={HOME_ALL_REGION}
        onSelectRegion={vi.fn()}
        canReorder={false}
        onReorder={vi.fn()}
      />,
    );

    expect(html).toContain('aria-pressed="true"');
    expect(html).toContain('data-active="true"');
    expect(html).toContain(">全部<");
    expect(html).toContain(">10<");
    expect(html).toContain(">HK<");
    expect(html).toContain(">SG<");
    expect(html).toContain(">US<");
  });

  it("marks only the selected region active while keeping the All button available", () => {
    const html = renderToStaticMarkup(
      <RegionTabs
        regions={[
          { code: "HK", count: 2 },
          { code: "SG", count: 3 },
        ]}
        selectedRegion="SG"
        onSelectRegion={vi.fn()}
        canReorder={false}
        onReorder={vi.fn()}
      />,
    );

    const allButtonMatch = html.match(
      /<button[^>]*data-active="false"[^>]*>.*?全部.*?<\/button>/,
    );
    const sgButtonMatch = html.match(
      /<button[^>]*data-active="true"[^>]*>.*?SG.*?<\/button>/,
    );
    expect(allButtonMatch).not.toBeNull();
    expect(sgButtonMatch).not.toBeNull();
    expect(html).toContain(">5<");
  });

  it("invokes onSelectRegion(HOME_ALL_REGION) when All button is clicked", () => {
    const onSelectRegion = vi.fn();
    const element = RegionTabs({
      regions: [
        { code: "HK", count: 2 },
        { code: "US", count: 4 },
      ],
      selectedRegion: "US",
      onSelectRegion,
      canReorder: false,
      onReorder: vi.fn(),
    });

    const leading = element.props.children.props.leadingContent;
    expect(leading.props["aria-pressed"]).toBe(false);
    expect(leading.props["data-active"]).toBe("false");
    leading.props.onClick();
    expect(onSelectRegion).toHaveBeenCalledTimes(1);
    expect(onSelectRegion).toHaveBeenCalledWith(HOME_ALL_REGION);
  });
});
