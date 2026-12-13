#pragma once
#include <string>
struct Protocol {
    std::string line, output;
    bool feed(char c) {
        if (c != '\n') {
            if (line.size() >= 64) return false;
            line += c;
        } else {
            output += line == "PING" ? "PONG\n" : "ERR\n";
            line.clear();
        }
        return true;
    }
};
