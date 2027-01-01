# Pharmacy POS Troubleshooting Guide

## Common Issues and Solutions

### 1. Application Won't Start

**Symptoms:**
- Application crashes immediately on launch
- Blank screen or frozen interface
- Error messages upon startup

**Solutions:**
1. **Check System Requirements**
   - Ensure minimum RAM (4GB) and processor speed requirements are met
   - Verify sufficient disk space is available

2. **Close Other Instances**
   - Check if another instance of Pharmacy POS is running
   - Use Task Manager (Windows) or Activity Monitor (macOS) to kill any stuck processes

3. **Clear Application Cache**
   - Close the application completely
   - Navigate to your data directory
   - Rename or delete the "cache" folder (if it exists)
   - Restart the application

4. **Check for Updates**
   - Visit our GitHub releases page
   - Download and install the latest version

### 2. Login Problems

**Symptoms:**
- Cannot log in with valid credentials
- Error messages about invalid username or password
- Account lockout after failed attempts

**Solutions:**
1. **Password Reset**
   - Use the command-line tool `resetpw` to reset passwords:
   ```
   ./pharmacy-pos-resetpw --user=username
   ```

2. **Verify Credentials**
   - Ensure username and password are entered correctly
   - Check for case sensitivity
   - Verify no extra spaces in fields

3. **Account Status**
   - Confirm the user account is active
   - Check if the account has been disabled by an administrator

### 3. Performance Issues

**Symptoms:**
- Slow response times
- Application freezing during operations
- High CPU or memory usage

**Solutions:**
1. **Close Unnecessary Applications**
   - Free up system resources
   - Close other programs running in background

2. **Database Optimization**
   - Run database maintenance (if available)
   - Check for database corruption
   - Consider upgrading hardware if needed

3. **Restart Application**
   - Completely close the application
   - Restart and monitor performance

### 4. Data Issues

**Symptoms:**
- Missing or corrupted data
- Database connection errors
- Inconsistent reports

**Solutions:**
1. **Restore from Backup**
   - Navigate to "Backup & Restore" section
   - Select a recent backup file
   - Confirm restoration

2. **Check Database Integrity**
   - Use built-in database check tools
   - Verify no corruption in data files

3. **Manual Data Recovery**
   - Check data directory for backup files
   - Follow manual recovery procedures if needed

### 5. Printing Problems

**Symptoms:**
- Receipts not printing
- Print jobs stuck in queue
- Printer configuration issues

**Solutions:**
1. **Printer Setup**
   - Ensure printer is properly connected and configured
   - Test printer with other applications

2. **Application Settings**
   - Check print settings in "Settings" menu
   - Verify receipt template configuration

3. **Driver Updates**
   - Update printer drivers to latest versions
   - Restart print spooler service (Windows) or CUPS (macOS/Linux)

## Advanced Troubleshooting

### 1. Database Corruption Recovery

**Warning:** This should be attempted only by experienced users or with professional help.

1. **Stop the Application**
   - Ensure no instances are running

2. **Locate Database Files**
   - Navigate to data directory
   - Look for SQLite database files (usually named `pharmacy.db`)

3. **Check Database Integrity**
   ```bash
   sqlite3 pharmacy.db ".tables"
   ```

4. **Attempt Recovery**
   - Use SQLite recovery tools if available
   - Restore from latest backup

### 2. Network Issues (if applicable)

**Symptoms:**
- Cloud sync failures
- Connection timeouts
- Proxy configuration problems

**Solutions:**
1. **Check Internet Connection**
   - Verify network connectivity
   - Test with other applications

2. **Proxy Settings**
   - Configure proxy settings in application preferences
   - Ensure firewall allows connections

3. **DNS Resolution**
   - Test DNS resolution for external services
   - Flush DNS cache if needed

### 3. File Permission Issues

**Symptoms:**
- Cannot save or load data
- Access denied errors
- Application crashes on startup

**Solutions:**
1. **Check Directory Permissions**
   - Ensure application has read/write access to data directory
   - Verify no restrictive file permissions

2. **Run as Administrator**
   - On Windows, try running with elevated privileges
   - On macOS/Linux, ensure proper user permissions

3. **Data Directory Location**
   - Consider moving data directory to a different location
   - Use command-line flag to specify data directory:
   ```
   ./pharmacy-pos --data-dir=/path/to/data/directory
   ```

## Contact Support

If the above solutions don't resolve your issues, please contact our support team with:

1. **Error Messages**: Copy and paste any error messages you see
2. **Steps to Reproduce**: Detail the actions leading to the problem
3. **System Information**:
   - Operating system version
   - Application version
   - Hardware specifications
4. **Logs**: Include relevant log files from the application data directory

### Support Contact
- Email: support@pharmacypos.com
- GitHub Issues: https://github.com/your-repo/pharmacy-pos/issues
- Community Forum: [Coming Soon]

## Prevention Tips

1. **Regular Backups**
   - Schedule automatic backups daily
   - Test backup restoration periodically

2. **System Maintenance**
   - Keep application updated
   - Monitor system resources regularly

3. **User Training**
   - Train staff on proper usage
   - Follow established procedures for data entry

4. **Documentation**
   - Maintain records of configuration changes
   - Document customizations or modifications

## Logging and Diagnostics

### Application Logs
The application generates logs in the data directory:
- Log files contain detailed information about operations and errors
- Useful for troubleshooting complex issues
- Logs are automatically rotated to prevent excessive disk usage

### Diagnostic Information
When reporting issues, include:
- Application version
- Operating system details
- Hardware specifications
- Steps taken before the problem occurred
- Any error messages or log entries

This troubleshooting guide should resolve most common issues with Pharmacy POS. For persistent problems or complex issues, please contact our support team for further assistance.