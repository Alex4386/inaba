package me.alex4386.inaba.yoke.thread

import inaba.v1.Server

/**
 * The hosts just read, as the list shows them: one that was online on the last read still counts as online, so a host is
 * shown offline only once two reads in a row say so; those online first, then by name. wasOnline is the ids the last
 * read said were online. Mirrors load() of Inaba Yoke's HostsList.swift.
 */
fun steadyHosts(read: List<Server.Host>, wasOnline: Set<String>): List<Server.Host> =
    read.map { if (!it.online && it.id in wasOnline) it.toBuilder().setOnline(true).build() else it }
        .sortedWith(compareBy({ !it.online }, { it.name.lowercase() }))
