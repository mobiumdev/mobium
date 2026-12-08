package dev.mobium;

import java.io.IOException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

/**
 * The mobium command for a Java install: {@code java -jar mobium.jar mcp} is
 * the MCP server, {@code java -jar mobium.jar skill install} the agent skill,
 * and the rest the CLI. It runs the release binary matching this jar's
 * version ({@link Release#binary()}), or MOBIUM_BIN_PATH, with the same
 * arguments, stdio and exit status.
 */
public final class Main {

    private Main() {}

    /**
     * Runs mobium with these arguments and exits with its status.
     *
     * @param args the mobium command line, such as {@code mcp} or {@code skill install}
     */
    public static void main(String[] args) {
        String bin = System.getenv("MOBIUM_BIN_PATH");
        try {
            if (bin == null || bin.isBlank()) bin = Release.binary();
        } catch (MobiumException e) {
            System.err.println("mobium: " + e.getMessage());
            System.exit(1);
        }
        List<String> cmd = new ArrayList<>();
        cmd.add(bin);
        cmd.addAll(Arrays.asList(args));
        try {
            Process p = new ProcessBuilder(cmd).inheritIO().start();
            System.exit(p.waitFor());
        } catch (IOException e) {
            System.err.println("mobium: could not run " + bin + ": " + e.getMessage());
            System.exit(1);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            System.exit(130);
        }
    }
}
