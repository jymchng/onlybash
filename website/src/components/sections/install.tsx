import { CodeBlock } from "@/components/code-block";
import { Reveal } from "@/components/reveal";

const install = "curl -fsSL https://raw.githubusercontent.com/jymchng/onlybash/main/install.sh | sh";

export function InstallSection() {
  return (
    <section id="install" className="scroll-mt-28 px-4 pb-4 pt-2 sm:px-6">
      <div className="mx-auto max-w-3xl">
        <Reveal>
          <CodeBlock code={install.slice(1)} label="install" prompt="" />
        </Reveal>
      </div>
    </section>
  );
}
